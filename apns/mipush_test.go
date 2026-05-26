package apns

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jsoniter "github.com/json-iterator/go"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func restoreMiPushStateForTest(t *testing.T) {
	t.Helper()

	originalConfig := miPushConfig
	originalClients := miPushClients
	t.Cleanup(func() {
		miPushConfig = originalConfig
		miPushClients = originalClients
	})
}

func TestConfigureMiPushStoresSettings(t *testing.T) {
	restoreMiPushStateForTest(t)

	ConfigureMiPush("secret-value", "com.example.app", "https://example.invalid", 3)

	if miPushConfig.AppSecret != "secret-value" {
		t.Fatalf("want app secret stored, got %q", miPushConfig.AppSecret)
	}
	if miPushConfig.PackageName != "com.example.app" {
		t.Fatalf("want package name stored, got %q", miPushConfig.PackageName)
	}
	if miPushConfig.BaseURL != "https://example.invalid" {
		t.Fatalf("want base url stored, got %q", miPushConfig.BaseURL)
	}
	if cap(miPushClients) != 3 {
		t.Fatalf("want client pool size 3, got %d", cap(miPushClients))
	}
}

func TestNormalizeMiPushConfigAppliesDefaults(t *testing.T) {
	cfg := normalizeMiPushConfig(MiPushConfig{})

	if cfg.BaseURL != defaultMiPushBaseURL {
		t.Fatalf("want default base url %q, got %q", defaultMiPushBaseURL, cfg.BaseURL)
	}
	if cfg.MaxClientCount != defaultMiPushPoolSize {
		t.Fatalf("want default pool size %d, got %d", defaultMiPushPoolSize, cfg.MaxClientCount)
	}
}

func TestReconfigureMiPushClientPoolPreservesSettingsAndUpdatesPoolSize(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-value",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 3,
	})

	reconfigureMiPushClientPool(2)

	if miPushConfig.AppSecret != "secret-value" {
		t.Fatalf("want app secret preserved, got %q", miPushConfig.AppSecret)
	}
	if miPushConfig.PackageName != "com.example.app" {
		t.Fatalf("want package name preserved, got %q", miPushConfig.PackageName)
	}
	if miPushConfig.BaseURL != "https://example.invalid" {
		t.Fatalf("want base url preserved, got %q", miPushConfig.BaseURL)
	}
	if miPushConfig.MaxClientCount != 2 {
		t.Fatalf("want max client count updated to 2, got %d", miPushConfig.MaxClientCount)
	}
	if cap(miPushClients) != 2 {
		t.Fatalf("want client pool size 2, got %d", cap(miPushClients))
	}
}

func TestValidateMiPushConfigRejectsMissingRequiredFields(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "",
		PackageName:    "",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	if err := ValidateMiPushConfig(); err == nil {
		t.Fatal("want validation error when app secret and package name are empty")
	}

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	if err := ValidateMiPushConfig(); err != nil {
		t.Fatalf("want validation to pass, got %v", err)
	}
}

func TestBuildMiPushRequestUsesPackageNameSnapshot(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	req, err := buildMiPushRequestWithPackageName(&PushMessage{
		DeviceToken: "reg-999",
		Body:        "body",
	}, "com.example.snapshot")
	if err != nil {
		t.Fatalf("buildMiPushRequest error: %v", err)
	}
	if req.RestrictedPackageName != "com.example.snapshot" {
		t.Fatalf("want snapshot package name, got %q", req.RestrictedPackageName)
	}
}

func TestBuildMiPushRequestMapsVisibleFieldsAndPayload(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	msg := &PushMessage{
		Id:          "msg-1",
		DeviceToken: "reg-123",
		DeviceKey:   "device-key-1",
		Title:       "hello",
		Subtitle:    "sub",
		Body:        "world",
		Sound:       "bell.caf",
		ExtParams: map[string]interface{}{
			"url":        "https://example.com",
			"group":      "demo",
			"delete":     "1",
			"ciphertext": "abc",
		},
	}

	req, err := buildMiPushRequest(msg)
	if err != nil {
		t.Fatalf("buildMiPushRequest error: %v", err)
	}

	if req.RegistrationID != "reg-123" {
		t.Fatalf("want registration id reg-123, got %q", req.RegistrationID)
	}
	if req.Title != "hello" {
		t.Fatalf("want title hello, got %q", req.Title)
	}
	if req.Description != "world" {
		t.Fatalf("want description world, got %q", req.Description)
	}
	if req.RestrictedPackageName != "com.example.app" {
		t.Fatalf("want package name com.example.app, got %q", req.RestrictedPackageName)
	}

	payload := decodeMiPushPayloadForTest(t, req.Payload)
	if payload["subtitle"] != "sub" {
		t.Fatalf("want subtitle in payload, got %#v", payload["subtitle"])
	}
	if payload["sound"] != "bell.caf" {
		t.Fatalf("want sound in payload, got %#v", payload["sound"])
	}
	if payload["id"] != "msg-1" {
		t.Fatalf("want id in payload, got %#v", payload["id"])
	}
	if payload["url"] != "https://example.com" {
		t.Fatalf("want url preserved in payload, got %#v", payload["url"])
	}
	if payload["group"] != "demo" {
		t.Fatalf("want group preserved in payload, got %#v", payload["group"])
	}
	if payload["delete"] != "1" {
		t.Fatalf("want delete preserved in payload, got %#v", payload["delete"])
	}
	if payload["ciphertext"] != "abc" {
		t.Fatalf("want ciphertext preserved in payload, got %#v", payload["ciphertext"])
	}
}

func TestBuildMiPushRequestUsesFallbackBodyForCiphertextOnlyMessage(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	msg := &PushMessage{
		DeviceToken: "reg-456",
		DeviceKey:   "device-key-2",
		Body:        "Empty Message",
		ExtParams: map[string]interface{}{
			"ciphertext": "encrypted-value",
		},
	}

	req, err := buildMiPushRequest(msg)
	if err != nil {
		t.Fatalf("buildMiPushRequest error: %v", err)
	}

	if req.Description != "Empty Message" {
		t.Fatalf("want fallback body preserved, got %q", req.Description)
	}
	if !strings.Contains(req.Payload, "ciphertext") {
		t.Fatalf("want ciphertext preserved in payload, got %q", req.Payload)
	}

	payload := decodeMiPushPayloadForTest(t, req.Payload)
	if payload["body"] != "Empty Message" {
		t.Fatalf("want fallback body in payload, got %#v", payload["body"])
	}
	if payload["ciphertext"] != "encrypted-value" {
		t.Fatalf("want ciphertext preserved, got %#v", payload["ciphertext"])
	}
}

func TestBuildMiPushRequestDoesNotAllowExtParamsToOverrideReservedPayloadFields(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	msg := &PushMessage{
		Id:          "msg-2",
		DeviceToken: "reg-789",
		DeviceKey:   "device-key-base",
		Title:       "base-title",
		Subtitle:    "base-subtitle",
		Body:        "base-body",
		Sound:       "base-sound.caf",
		ExtParams: map[string]interface{}{
			"title":      "override-title",
			"BODY":       "override-body",
			"device_Key": "override-device-key",
			"sound":      "override-sound.caf",
			"id":         "override-id",
			"url":        "https://example.com/ok",
		},
	}

	req, err := buildMiPushRequest(msg)
	if err != nil {
		t.Fatalf("buildMiPushRequest error: %v", err)
	}

	payload := decodeMiPushPayloadForTest(t, req.Payload)
	if payload["title"] != "base-title" {
		t.Fatalf("want reserved title preserved, got %#v", payload["title"])
	}
	if payload["body"] != "base-body" {
		t.Fatalf("want reserved body preserved, got %#v", payload["body"])
	}
	if payload["device_key"] != "device-key-base" {
		t.Fatalf("want reserved device_key preserved, got %#v", payload["device_key"])
	}
	if payload["sound"] != "base-sound.caf" {
		t.Fatalf("want reserved sound preserved, got %#v", payload["sound"])
	}
	if payload["id"] != "msg-2" {
		t.Fatalf("want reserved id preserved, got %#v", payload["id"])
	}
	if payload["url"] != "https://example.com/ok" {
		t.Fatalf("want non-reserved field preserved, got %#v", payload["url"])
	}
	if _, exists := payload["BODY"]; exists {
		t.Fatalf("want conflicting BODY key skipped, got %#v", payload["BODY"])
	}
	if _, exists := payload["device_Key"]; exists {
		t.Fatalf("want conflicting device_Key key skipped, got %#v", payload["device_Key"])
	}
}

func TestBuildMiPushRequestReturnsErrorWhenPackageNameMissing(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret",
		PackageName:    "",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	_, err := buildMiPushRequest(&PushMessage{
		DeviceToken: "reg-000",
		DeviceKey:   "device-key-0",
		Body:        "body",
	})
	if err == nil {
		t.Fatal("want error when package name is empty")
	}
}

func TestSendMiPushPostsExpectedFormRequest(t *testing.T) {
	restoreMiPushStateForTest(t)

	msg := &PushMessage{
		Id:          "msg-http-1",
		DeviceToken: "reg-http-1",
		DeviceKey:   "device-http-1",
		Title:       "hello",
		Subtitle:    "sub",
		Body:        "world",
		Sound:       "bell.caf",
		ExtParams: map[string]interface{}{
			"url": "https://example.com/path",
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("want POST request, got %s", r.Method)
		}
		if r.URL.Path != "/v3/message/regid" {
			t.Fatalf("want path /v3/message/regid, got %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "key=secret-http-1" {
			t.Fatalf("want authorization header key=secret-http-1, got %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Fatalf("want form content type, got %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm error: %v", err)
		}
		if got := r.Form.Get("registration_id"); got != "reg-http-1" {
			t.Fatalf("want registration_id reg-http-1, got %q", got)
		}
		if got := r.Form.Get("restricted_package_name"); got != "com.example.app" {
			t.Fatalf("want restricted_package_name com.example.app, got %q", got)
		}
		if got := r.Form.Get("title"); got != "hello" {
			t.Fatalf("want title hello, got %q", got)
		}
		if got := r.Form.Get("description"); got != "world" {
			t.Fatalf("want description world, got %q", got)
		}

		payload := decodeMiPushPayloadForTest(t, r.Form.Get("payload"))
		if payload["id"] != "msg-http-1" {
			t.Fatalf("want payload id msg-http-1, got %#v", payload["id"])
		}
		if payload["subtitle"] != "sub" {
			t.Fatalf("want payload subtitle sub, got %#v", payload["subtitle"])
		}
		if payload["url"] != "https://example.com/path" {
			t.Fatalf("want payload url preserved, got %#v", payload["url"])
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","code":0}`))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-http-1",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := sendMiPush(msg)
	if err != nil {
		t.Fatalf("sendMiPush error: %v", err)
	}
	if code != 200 {
		t.Fatalf("want status code 200, got %d", code)
	}
}

func TestPushReturnsMiPushErrorAs500(t *testing.T) {
	restoreMiPushStateForTest(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"error","code":10070,"description":"invalid registration_id"}`))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-http-2",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := Push(&PushMessage{
		DeviceToken: "reg-http-2",
		Body:        "body",
	})
	if code != 500 {
		t.Fatalf("want status code 500, got %d", code)
	}
	if err == nil {
		t.Fatal("want error when MiPush returns error result")
	}
	if !strings.Contains(err.Error(), "invalid registration_id") {
		t.Fatalf("want error to contain MiPush description, got %v", err)
	}
}

func TestSendMiPushReturnsClientToSnapshotPool(t *testing.T) {
	restoreMiPushStateForTest(t)

	requestSeen := make(chan *http.Request, 1)
	releaseResponse := make(chan struct{})
	clientPool := make(chan *http.Client, 1)
	clientPool <- &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requestSeen <- req.Clone(req.Context())
			<-releaseResponse
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"result":"ok","code":0}`)),
			}, nil
		}),
	}

	configMu.Lock()
	miPushConfig = normalizeMiPushConfig(MiPushConfig{
		AppSecret:      "old-secret",
		PackageName:    "com.example.old",
		BaseURL:        "https://old.example.invalid",
		MaxClientCount: 1,
	})
	miPushClients = clientPool
	configMu.Unlock()

	resultCh := make(chan struct {
		code int
		err  error
	}, 1)

	go func() {
		code, err := sendMiPush(&PushMessage{
			DeviceToken: "reg-snapshot",
			Body:        "body",
		})
		resultCh <- struct {
			code int
			err  error
		}{code: code, err: err}
	}()

	req := <-requestSeen

	configMu.Lock()
	miPushConfig = normalizeMiPushConfig(MiPushConfig{
		AppSecret:      "new-secret",
		PackageName:    "com.example.new",
		BaseURL:        "https://new.example.invalid",
		MaxClientCount: 1,
	})
	miPushClients = make(chan *http.Client, 1)
	configMu.Unlock()

	close(releaseResponse)

	result := <-resultCh
	if result.err != nil {
		t.Fatalf("sendMiPush error: %v", result.err)
	}
	if result.code != 200 {
		t.Fatalf("want status code 200, got %d", result.code)
	}
	if got := req.URL.String(); got != "https://old.example.invalid/v3/message/regid" {
		t.Fatalf("want request to use snapshot base url, got %q", got)
	}
	if got := req.Header.Get("Authorization"); got != "key=old-secret" {
		t.Fatalf("want request to use snapshot auth, got %q", got)
	}
	if len(clientPool) != 1 {
		t.Fatalf("want client returned to original pool, old pool len=%d", len(clientPool))
	}
	if len(miPushClients) != 0 {
		t.Fatalf("want new global pool untouched, got len=%d", len(miPushClients))
	}
}

func TestSendMiPushIncludesStatusAndBodyForHTTPError(t *testing.T) {
	restoreMiPushStateForTest(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream bad gateway", http.StatusBadGateway)
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-http-3",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := sendMiPush(&PushMessage{
		DeviceToken: "reg-http-3",
		Body:        "body",
	})
	if code != 500 {
		t.Fatalf("want status code 500, got %d", code)
	}
	if err == nil {
		t.Fatal("want error for non-200 response")
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("want error to include HTTP status, got %v", err)
	}
	if !strings.Contains(err.Error(), "upstream bad gateway") {
		t.Fatalf("want error to include response body, got %v", err)
	}
}

func TestSendMiPushIncludesStatusAndBodyForDecodeError(t *testing.T) {
	restoreMiPushStateForTest(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-json-response"))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-http-4",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := sendMiPush(&PushMessage{
		DeviceToken: "reg-http-4",
		Body:        "body",
	})
	if code != 500 {
		t.Fatalf("want status code 500, got %d", code)
	}
	if err == nil {
		t.Fatal("want error for invalid json response")
	}
	if !strings.Contains(err.Error(), "200") {
		t.Fatalf("want error to include HTTP status, got %v", err)
	}
	if !strings.Contains(err.Error(), "not-json-response") {
		t.Fatalf("want error to include response body, got %v", err)
	}
}

func TestSendMiPushAcceptsSuccessfulResponseWithObjectData(t *testing.T) {
	restoreMiPushStateForTest(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","code":0,"description":"成功","data":{"day_acked":"1","id":"scm-test","day_quota":"10000"},"info":"Received push messages for 1 REGID"}`))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-http-5",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := sendMiPush(&PushMessage{
		DeviceToken: "reg-http-5",
		Body:        "body",
	})
	if err != nil {
		t.Fatalf("want success for object data response, got %v", err)
	}
	if code != 200 {
		t.Fatalf("want status code 200, got %d", code)
	}
}

func TestReCreateAPNSReconfiguresMiPushPoolWithoutAPNSSetup(t *testing.T) {
	restoreMiPushStateForTest(t)

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-recreate",
		PackageName:    "com.example.app",
		BaseURL:        "https://example.invalid",
		MaxClientCount: 1,
	})

	if err := ReCreateAPNS(3); err != nil {
		t.Fatalf("want ReCreateAPNS to reconfigure MiPush pool without APNS dependency, got %v", err)
	}
	if miPushConfig.MaxClientCount != 3 {
		t.Fatalf("want max client count updated to 3, got %d", miPushConfig.MaxClientCount)
	}
	if cap(miPushClients) != 3 {
		t.Fatalf("want client pool size 3, got %d", cap(miPushClients))
	}
}

func decodeMiPushPayloadForTest(t *testing.T, payload string) map[string]interface{} {
	t.Helper()

	var decoded map[string]interface{}
	if err := jsoniter.UnmarshalFromString(payload, &decoded); err != nil {
		t.Fatalf("payload should be valid json: %v", err)
	}
	return decoded
}
