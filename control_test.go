package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestControlFailureLeavesRuntimeUsable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		code    int
		funding bool
		want    string
	}{
		{"missing", 0, false, "缺少有效的额度密钥"}, {"unauthorized", 401, false, "重新进行设备授权"},
		{"fundingDenied", 403, true, "账单权限"}, {"fundingUnauthorized", 401, true, "重新进行设备授权"},
		{"offline", -1, false, "稍后重试"}, {"server", 503, true, "503"}, {"rate", 429, false, "429"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(fixture)
			if tc.code == 0 {
				raw = []byte(strings.Replace(fixture, `"control_key":"control-fixture",`, "", 1))
			}
			s := newService(func(method string, b []byte) ([]byte, error) {
				var req api.HTTPRequest
				if method != abi.MethodHostHTTPDo || json.Unmarshal(b, &req) != nil {
					t.Fatalf("unexpected RPC: %s", method)
				}
				if req.URL == gateway+"/models" || req.URL == gateway+"/chat/completions" {
					if req.Headers.Get("Authorization") != "Bearer runtime-fixture" {
						t.Fatal("wrong runtime authorization")
					}
					return reply(api.HTTPResponse{StatusCode: 200, Body: []byte(`{"data":[{"id":"m"}]}`)})
				}
				if tc.code == 0 || !strings.HasPrefix(req.URL, control+"/workspaces/") || req.Headers.Get("Authorization") != "Bearer control-fixture" {
					t.Fatal("unexpected billing request")
				}
				if tc.funding && strings.HasSuffix(req.URL, "/current") {
					return reply(api.HTTPResponse{StatusCode: 200, Body: []byte(`{"activeWorkspaceId":"ws"}`)})
				}
				if tc.code < 0 {
					return nil, errors.New("private-data")
				}
				return reply(api.HTTPResponse{StatusCode: tc.code, Headers: http.Header{"Retry-After": {"15"}}, Body: []byte("private-data")})
			})
			a := rpc[api.AuthParseResponse](t, s, abi.MethodAuthParse, api.AuthParseRequest{RawJSON: raw})
			if !a.Handled || a.Auth.Disabled {
				t.Fatal("runtime credential rejected")
			}
			k, err := parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			_, err = (client{host: s.host}).quota(k)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-data") || tc.code != 0 && tc.code != 401 && strings.Contains(err.Error(), "重新进行设备授权") {
				t.Fatalf("quota: %v", err)
			}
			if tc.code == 429 {
				var e *abi.Error
				if !errors.As(err, &e) || !e.Retryable || e.RetryAfterSeconds != 15 {
					t.Fatal("lost retry hint")
				}
			}
			refreshed := rpc[api.AuthRefreshResponse](t, s, abi.MethodAuthRefresh, api.AuthRefreshRequest{StorageJSON: raw})
			if refreshed.Auth.Disabled || string(refreshed.Auth.StorageJSON) != string(raw) {
				t.Fatal("runtime modified")
			}
			rpc[api.ExecutorResponse](t, s, abi.MethodExecutorExecute, api.ExecutorRequest{Model: "m", StorageJSON: raw, Payload: []byte(`{"model":"m"}`)})
		})
	}
}
