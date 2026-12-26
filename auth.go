package main

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const devices = control + "/cli/device-authorizations"

type device struct {
	DeviceID, DeviceSecret, UserCode, ActivationURL string
	ExpiresAt                                       time.Time
	PollIntervalSeconds                             int
	next                                            time.Time
	busy                                            bool
}

func (s *service) start(c client) (any, error) {
	var d device
	if err := c.query(devices, "", "", object{"cliVersion": version, "host": "CPA OpenDesign Go", "profile": "prod"}, &d); err != nil {
		return nil, err
	}
	u, err := url.Parse(d.ActivationURL)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != "open-design.ai" && !strings.HasSuffix(u.Host, ".open-design.ai")) || d.DeviceID == "" || d.DeviceSecret == "" || !time.Now().Before(d.ExpiresAt) {
		return nil, errors.New("invalid OpenDesign device authorization")
	}
	state := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, old := range s.pending {
		if time.Now().After(old.ExpiresAt) {
			delete(s.pending, id)
		}
	}
	s.pending[state] = &d
	return api.AuthLoginStartResponse{Provider: provider, URL: d.ActivationURL, State: state, ExpiresAt: d.ExpiresAt, Metadata: object{"user_code": d.UserCode}}, nil
}

func (s *service) poll(c client, state string) (api.AuthLoginPollResponse, error) {
	pending := api.AuthLoginPollResponse{Status: api.AuthLoginStatusPending}
	failed := api.AuthLoginPollResponse{Status: api.AuthLoginStatusError, Message: "OpenDesign 授权已失效或被拒绝，请重新登录"}
	s.mu.Lock()
	d := s.pending[state]
	if d == nil || !time.Now().Before(d.ExpiresAt) {
		delete(s.pending, state)
		s.mu.Unlock()
		return failed, nil
	}
	if d.busy || time.Now().Before(d.next) {
		s.mu.Unlock()
		return pending, nil
	}
	d.busy = true
	s.mu.Unlock()
	var token struct {
		Status, RuntimeKey, ControlKey string
		User                           struct{ ID, AppUserID, Email, RuntimeKey, ControlKey string }
	}
	err := c.query(devices+"/"+url.PathEscape(d.DeviceID)+"/token", "", "", object{"deviceSecret": d.DeviceSecret}, &token)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[state] != d || !time.Now().Before(d.ExpiresAt) {
		delete(s.pending, state)
		return failed, nil
	}
	d.busy = false
	d.next = time.Now().Add(time.Duration(max(2, d.PollIntervalSeconds)) * time.Second)
	if err != nil {
		var e *abi.Error
		if errors.As(err, &e) && !e.Retryable {
			delete(s.pending, state)
			return failed, nil
		}
		return pending, nil
	}
	switch strings.ToLower(token.Status) {
	case "expired", "denied", "cancelled", "canceled", "rejected":
		delete(s.pending, state)
		return failed, nil
	case "pending":
		return pending, nil
	}
	delete(s.pending, state)
	k := credential{Type: provider, AuthKind: "oauth", OAuthProvider: provider, UID: cmp.Or(token.User.ID, token.User.AppUserID, token.User.Email), Email: token.User.Email, Runtime: cmp.Or(token.RuntimeKey, token.User.RuntimeKey), Control: cmp.Or(token.ControlKey, token.User.ControlKey)}
	raw, _ := json.Marshal(k)
	if _, err = parse(raw); err != nil {
		return failed, nil
	}
	return api.AuthLoginPollResponse{Status: api.AuthLoginStatusSuccess, Auth: k.auth(raw, "")}, nil
}

type credential struct {
	Note          string `json:"note,omitempty"`
	Type          string `json:"type"`
	AuthKind      string `json:"auth_kind"`
	OAuthProvider string `json:"oauth_provider"`
	UID           string `json:"uid"`
	Email         string `json:"email,omitempty"`
	Runtime       string `json:"runtime_key"`
	Control       string `json:"control_key"`
	Prefix        string `json:"prefix,omitempty"`
	Disabled      bool   `json:"disabled,omitempty"`
	Proxy         string `json:"proxy_url,omitempty"`
}

// Only runtime access is required for model discovery and inference. A missing
// control key must be reported by the quota path, not disable a working key.
func parse(raw []byte) (credential, error) {
	var k credential
	if json.Unmarshal(raw, &k) != nil || k.Type != provider || k.UID == "" || k.Runtime == "" || strings.ContainsAny(k.Runtime, " \t\r\n") {
		return credential{}, errors.New("OpenDesign 凭据不完整，请重新登录")
	}
	return k, nil
}

func (k credential) auth(raw []byte, name string) api.AuthData {
	hash := sha256.Sum256([]byte(k.UID))
	id := fmt.Sprintf("%s-%x", provider, hash[:10])
	if name == "" {
		name = id + ".json"
	}
	// Keep file-level aliases, exclusions and future CPA fields byte-for-byte.
	return api.AuthData{Provider: provider, ID: id, FileName: name, Label: cmp.Or(k.Email, id), Prefix: k.Prefix, ProxyURL: k.Proxy, Disabled: k.Disabled, StorageJSON: raw, Metadata: object{"note": k.Note, "email": k.Email, "uid": k.UID, "auth_kind": "oauth"}, Attributes: map[string]string{"auth_provider": provider}, NextRefreshAfter: time.Now().Add(24 * time.Hour)}
}
