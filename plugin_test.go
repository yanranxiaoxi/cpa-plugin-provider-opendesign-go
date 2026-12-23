package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const fixture = `{"type":"opendesign-go","uid":"u1","control_key":"control-fixture","runtime_key":"runtime-fixture","model_aliases":[{"name":"m","alias":"alias"}],"excluded_models":["n"]}`

func reply(v any) ([]byte, error) { return json.Marshal(object{"ok": true, "result": v}) }
func rpc[T any](t *testing.T, s *service, method string, input any) T {
	t.Helper()
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var env abi.Envelope
	var out T
	if err = json.Unmarshal(s.Call(method, b), &env); err != nil || !env.OK {
		t.Fatalf("%s: %v %v", method, err, env.Error)
	}
	if err = json.Unmarshal(env.Result, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func mock(t *testing.T, fn func(api.HTTPRequest) string) *service {
	return newService(func(method string, b []byte) ([]byte, error) {
		var req api.HTTPRequest
		if method != abi.MethodHostHTTPDo || json.Unmarshal(b, &req) != nil {
			t.Fatal(method)
		}
		return reply(api.HTTPResponse{StatusCode: 200, Body: []byte(fn(req))})
	})
}

func TestProviderIdentity(t *testing.T) {
	s := newService(nil)
	for _, method := range []string{abi.MethodAuthIdentifier, abi.MethodExecutorIdentifier, abi.MethodQuotaIdentifier} {
		got := rpc[struct{ Identifier string }](t, s, method, object{})
		if got.Identifier != "opendesign-go" {
			t.Fatalf("%s: %q", method, got.Identifier)
		}
	}
	k, err := parse([]byte(fixture))
	if err != nil || !strings.HasPrefix(k.auth([]byte(fixture), "").FileName, "opendesign-go-") {
		t.Fatal("invalid OpenDesign Go credential identity")
	}
}

func TestDeviceLogin(t *testing.T) {
	approved := false
	s := mock(t, func(r api.HTTPRequest) string {
		if r.Method != "POST" || r.Headers.Get("Authorization") != "" {
			t.Fatal("bad device request")
		}
		switch r.URL {
		case devices:
			return `{"deviceId":"test","deviceSecret":"temporary","activationUrl":"https://open-design.ai/cli/activate?deviceId=test","expiresAt":"2099-03-01T00:00:00Z"}`
		case devices + "/test/token":
			if !approved {
				return `{"status":"pending"}`
			}
			return `{"status":"approved","user":{"id":"u1","email":"trial@example.org"},"controlKey":"a","runtimeKey":"b"}`
		default:
			t.Fatal(r.URL)
			return ""
		}
	})
	start := rpc[api.AuthLoginStartResponse](t, s, abi.MethodAuthLoginStart, object{})
	if b, _ := json.Marshal(start); bytes.Contains(b, []byte("temporary")) || start.State == "" {
		t.Fatal("device secret leaked or state missing")
	}
	poll := func() api.AuthLoginPollResponse {
		return rpc[api.AuthLoginPollResponse](t, s, abi.MethodAuthLoginPoll, object{"State": start.State})
	}
	if poll().Status != api.AuthLoginStatusPending {
		t.Fatal("expected pending")
	}
	approved = true
	s.pending[start.State].next = time.Time{}
	got := poll()
	if got.Status != api.AuthLoginStatusSuccess || got.Auth.Label != "trial@example.org" || poll().Status != api.AuthLoginStatusError {
		t.Fatal("approval or replay prevention failed")
	}
	parsed := rpc[api.AuthParseResponse](t, newService(nil), abi.MethodAuthParse, api.AuthParseRequest{RawJSON: got.Auth.StorageJSON})
	if !parsed.Handled || parsed.Auth.ID != got.Auth.ID {
		t.Fatal("restart lost auth")
	}
}

func TestRejectedAndExpired(t *testing.T) {
	s := mock(t, func(r api.HTTPRequest) string { return `{"status":"denied"}` })
	for _, d := range []time.Duration{-time.Minute, time.Minute} {
		s.pending["state"] = &device{ExpiresAt: time.Now().Add(d)}
		if got, _ := s.poll(client{host: s.host}, "state"); got.Status != api.AuthLoginStatusError || len(s.pending) != 0 || got.Auth.StorageJSON != nil {
			t.Fatal("invalid authorization accepted")
		}
	}
}

func TestModelCatalogAndRefresh(t *testing.T) {
	s := mock(t, func(r api.HTTPRequest) string {
		if r.URL != gateway+"/models" || r.Headers.Get("Authorization") != "Bearer runtime-fixture" {
			t.Fatal("bad catalog request")
		}
		return `{"data":[{"id":"m","metadata":{"context_limit":10000}},{"id":"m"},{"id":"n"},{"id":"disabled","enabled":false}]}`
	})
	a := rpc[api.AuthRefreshResponse](t, s, abi.MethodAuthRefresh, api.AuthRefreshRequest{StorageJSON: []byte(fixture)})
	if string(a.Auth.StorageJSON) != fixture {
		t.Fatal("refresh discarded model settings")
	}
	catalog := rpc[api.ModelResponse](t, s, abi.MethodModelForAuth, api.AuthModelRequest{StorageJSON: a.Auth.StorageJSON})
	if len(catalog.Models) != 2 || catalog.Models[0].ContextLength != 10000 || catalog.Models[1].ID != "n" {
		t.Fatal("expected complete original catalog")
	}
}

func TestChatCatalogCapabilities(t *testing.T) {
	s := mock(t, func(api.HTTPRequest) string {
		return `{"data":[
			{"id":"image","architecture":{"output_modalities":["image"]}},
			{"id":"tts","architecture":{"output_modalities":["audio"]}},
			{"id":"video","architecture":{"modality":"text->video"}},
			{"id":"embedding","architecture":{"output_modalities":["embedding"]}},
			{"id":"rerank","architecture":{"output_modalities":["score"]}},
			{"id":"vision","architecture":{"input_modalities":["text"," IMAGE ","image"],"output_modalities":["image","TEXT"]},"metadata":{"context_limit":8192,"output_budget":1024}},
			{"id":"ocr","architecture":{"modality":"image+file->text"}},
			{"id":"legacy"}
		]}`
	})
	got := rpc[api.ModelResponse](t, s, abi.MethodModelForAuth, api.AuthModelRequest{StorageJSON: []byte(fixture)}).Models
	if len(got) != 3 || got[0].ID != "vision" || got[1].ID != "ocr" || got[2].ID != "legacy" {
		t.Fatalf("unexpected chat models: %+v", got)
	}
	for _, m := range got {
		if m.Type != provider || !slices.Equal(m.SupportedGenerationMethods, []string{"chat"}) || !slices.Equal(m.SupportedOutputModalities, []string{"text"}) {
			t.Fatalf("unexpected capabilities: %+v", m)
		}
	}
	if !slices.Equal(got[0].SupportedInputModalities, []string{"text", "image"}) || !slices.Equal(got[1].SupportedInputModalities, []string{"image", "file"}) {
		t.Fatal("lost multimodal inputs")
	}
	if m := got[0]; m.ContextLength != 8192 || m.InputTokenLimit != 8192 || m.MaxCompletionTokens != 1024 || m.OutputTokenLimit != 1024 {
		t.Fatalf("unexpected token limits: %+v", m)
	}
}

func TestCatalogParametersAndDefaults(t *testing.T) {
	s := mock(t, func(api.HTTPRequest) string {
		return `{"data":[
			{"id":"advanced","supported_parameters":["reasoning","include_reasoning"],"supports_reasoning":true,
			 "context_length":1048000,"max_completion_tokens":32000,
			 "metadata":{"capability":"advanced","cost":"low","reasoning_effort":"high","context_limit":8192,"output_budget":1024}},
			{"id":"partial","supports_reasoning":true,"context_length":-1,"max_completion_tokens":2048,
			 "metadata":{"context_limit":4096,"output_budget":8192}},
			{"id":"legacy"}
		]}`
	})
	got := rpc[api.ModelResponse](t, s, abi.MethodModelForAuth, api.AuthModelRequest{StorageJSON: []byte(fixture)}).Models
	if len(got) != 3 {
		t.Fatalf("unexpected catalog: %+v", got)
	}
	m := got[0]
	if m.ContextLength != 1048000 || m.InputTokenLimit != 1048000 || m.MaxCompletionTokens != 32000 || m.OutputTokenLimit != 32000 {
		t.Fatalf("top-level limits lost: %+v", m)
	}
	if !slices.Equal(m.SupportedParameters, []string{"reasoning", "include_reasoning"}) || m.Thinking == nil || len(m.Thinking.Levels) != 0 || m.Description != "能力：advanced · 成本档次：low · 默认思考：high" {
		t.Fatalf("unexpected reasoning metadata: %+v", m)
	}
	if m := got[1]; m.ContextLength != 4096 || m.OutputTokenLimit != 2048 || m.Description != "支持思考" || m.Thinking == nil {
		t.Fatalf("unexpected fallback: %+v", m)
	}
	if m := got[2]; m.Description != "" || len(m.SupportedParameters) != 0 || m.Thinking != nil {
		t.Fatalf("invented legacy capabilities: %+v", m)
	}
}

func TestWorkspaceQuota(t *testing.T) {
	s := mock(t, func(r api.HTTPRequest) string {
		if r.Headers.Get("Authorization") != "Bearer control-fixture" {
			t.Fatal("wrong billing key")
		}
		if r.URL == control+"/workspaces/current" {
			return `{"activeWorkspaceId":"chosen","workspaceId":"other"}`
		}
		if r.URL != control+"/workspaces/chosen/billing/funding-check" || r.Headers.Get("X-Vela-Workspace-Id") != "chosen" {
			t.Fatal("wrong workspace")
		}
		return `{"balanceUsd":"0.00","codingPlan":{"tier":"go","windows":[{"durationSeconds":18000,"limitCredits":"40","remainingCredits":"10","resetsAt":"2026-12-18T08:00:00+08:00"},{"durationSeconds":604800,"limitCredits":100,"usedCredits":100,"resetsAt":"2026-12-25T08:00:00+08:00"},{"durationSeconds":300,"limitCredits":0}]}}`
	})
	q := rpc[api.QuotaFetchResponse](t, s, abi.MethodQuotaFetch, api.QuotaFetchRequest{StorageJSON: []byte(fixture)})
	if len(q.Summary) != 1 || q.Summary[0].Value != 0 || q.Subscription.TierID != "go" || len(q.Groups) != 1 {
		t.Fatal(q)
	}
	b := q.Groups[0].Buckets
	if len(b) != 2 || b[0].Window != "5h" || b[0].RemainingFraction != .25 || b[0].ResetTime != "2026-12-18T00:00:00Z" || b[1].Window != "weekly" || b[1].RemainingFraction != 0 || b[1].ResetTime != "2026-12-25T00:00:00Z" {
		t.Fatal(b)
	}
}

func TestChatAndRateLimit(t *testing.T) {
	s := mock(t, func(r api.HTTPRequest) string {
		if r.URL != gateway+"/chat/completions" || !bytes.Contains(r.Body, []byte(`"model":"m"`)) || !bytes.Contains(r.Body, []byte(`"tools"`)) || r.Headers.Get("Authorization") != "Bearer runtime-fixture" {
			t.Fatal("wrong model, credentials or tools")
		}
		if !bytes.Contains(r.Body, []byte(`"reasoning_effort":"low"`)) {
			t.Fatal("reasoning effort was dropped or overridden")
		}
		return `{"choices":[]}`
	})
	req := api.ExecutorRequest{StorageJSON: []byte(fixture), Model: "m", Payload: []byte(`{"model":"alias","tools":[],"reasoning_effort":"low"}`)}
	rpc[api.ExecutorResponse](t, s, abi.MethodExecutorExecute, req)
	s.host = func(string, []byte) ([]byte, error) {
		return reply(api.HTTPResponse{StatusCode: 429, Headers: http.Header{"Retry-After": {"30"}}, Body: []byte("sensitive")})
	}
	b, _ := json.Marshal(req)
	res := s.Call(abi.MethodExecutorExecute, b)
	var env abi.Envelope
	if json.Unmarshal(res, &env) != nil || env.Error == nil || env.Error.HTTPStatus != 429 || env.Error.RetryAfterSeconds != 30 || bytes.Contains(res, []byte("sensitive")) {
		t.Fatal("bad error mapping")
	}
}

func TestStreamBoundaries(t *testing.T) {
	var out strings.Builder
	chunks := []string{"da", "ta: {\"ok\":true}\r\n\r\ndata: [DO", "NE]\n\n"}
	closed := false
	c := client{host: func(method string, raw []byte) ([]byte, error) {
		var r struct {
			Payload []byte
			Error   string
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		switch method {
		case abi.MethodHostHTTPStreamRead:
			part := chunks[0]
			chunks = chunks[1:]
			return reply(object{"payload": []byte(part)})
		case abi.MethodHostStreamEmit:
			out.Write(r.Payload)
		case abi.MethodHostStreamClose:
			closed = r.Error == ""
		case abi.MethodHostHTTPStreamClose:
		default:
			t.Fatal(method)
		}
		return reply(object{})
	}}
	c.pipe("in", "out")
	if !closed || out.String() != "data: {\"ok\":true}\n\ndata: [DONE]\n\n" {
		t.Fatal(out.String())
	}
}

func TestRegistrationLogo(t *testing.T) {
	reg := rpc[struct {
		Metadata api.Metadata `json:"metadata"`
	}](t, newService(nil), abi.MethodPluginRegister, object{})
	if !strings.HasPrefix(reg.Metadata.Logo, "data:image/png;base64,iVBORw0KGgo") {
		t.Fatal("plugin logo must be an embedded PNG data URL")
	}
}

func TestOAuthEntryUsesFramelessLogo(t *testing.T) {
	id := rpc[struct {
		Entries []api.AuthProviderEntry `json:"entries"`
	}](t, newService(nil), abi.MethodAuthIdentifier, object{})
	if len(id.Entries) != 1 || !strings.HasPrefix(id.Entries[0].Logo, "data:image/png;base64,") || id.Entries[0].Logo == logoURL {
		t.Fatal("OAuth entry must use its own frameless logo")
	}
}
