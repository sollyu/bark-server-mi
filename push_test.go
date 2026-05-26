package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/finb/bark-server/v2/apns"
	"github.com/finb/bark-server/v2/database"
	"github.com/gofiber/fiber/v2"
	jsoniter "github.com/json-iterator/go"
	"github.com/urfave/cli/v2"
)

const (
	key                = "MemoryBaseKey"
	testRegistrationID = "test-registration-id"
	testMiPushSecret   = "test-secret"
	testPackageName    = "com.example.app"
	defaultMiPushBody  = `{"result":"ok","code":0,"description":"accepted"}`
)

var (
	app                 *fiber.App
	defaultMiPushServer *httptest.Server
	fakeMiPushStateMu   sync.Mutex
	fakeMiPushState     = fakeMiPushResponse{
		statusCode:   http.StatusOK,
		responseBody: defaultMiPushBody,
	}
)

type fakeMiPushResponse struct {
	statusCode   int
	responseBody string
}

func TestMain(m *testing.M) {
	restoreFakeMiPushResponse(fakeMiPushResponse{
		statusCode:   http.StatusOK,
		responseBody: defaultMiPushBody,
	})
	defaultMiPushServer = newFakeMiPushServer()
	apns.ConfigureMiPush(testMiPushSecret, testPackageName, defaultMiPushServer.URL, 1)

	db = database.NewMemBase()
	_, _ = db.SaveDeviceTokenByKey(key, testRegistrationID)
	app = NewServer()

	code := m.Run()
	defaultMiPushServer.Close()
	os.Exit(code)
}

func TestRegister(t *testing.T) {
	Endpoint(t, []APITestCase{
		{
			Name:           "Normal registration",
			Method:         "GET",
			URL:            "/register?devicetoken=" + testRegistrationID,
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "Registration with key",
			Method:         "GET",
			URL:            "/register?key=" + key + "&devicetoken=" + testRegistrationID,
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "Registration with wrong key",
			Method:         "GET",
			URL:            "/register?key=" + "wrongKey" + "&devicetoken=" + testRegistrationID,
			Body:           "",
			IsJson:         false,
			WantStatusCode: 500,
		},
		{
			Name:           "Registration without devicetoken",
			Method:         "GET",
			URL:            "/register?key=" + key,
			Body:           "",
			IsJson:         false,
			WantStatusCode: 400,
		},
	})
}

func TestPushTitleAndBody(t *testing.T) {
	// Correct push
	Endpoint(t, []APITestCase{
		{
			Name:           "GET push body",
			Method:         "GET",
			URL:            "/" + key + "/body",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "GET push title body",
			Method:         "GET",
			URL:            "/" + key + "/title/body",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "GET push title subtitle body",
			Method:         "GET",
			URL:            "/" + key + "/title/subtitle/body",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST push body",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "body=body",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST push title body",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "title=title&body=body",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST push title subtitle body",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "title=title&subtitle=subtitle&body=body",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "GET title subtitle body URL parameters",
			Method:         "GET",
			URL:            "/" + key + "?title=title&subtitle=subtitle&body=body",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST title subtitle body POST parameters",
			Method:         "GET",
			URL:            "/" + key,
			Body:           "title=title&subtitle=subtitle&body=body",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST title subtitle body JSON parameters",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "{\"title\":\"title\",\"subtitle\":\"subtitle\",\"body\":\"body\"}",
			IsJson:         true,
			WantStatusCode: 200,
		},
		{
			Name:           "POST V2 title subtitle body",
			Method:         "POST",
			URL:            "/push",
			Body:           "device_key=" + key + "&title=title&subtitle=subtitle&body=body",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST title subtitle body JSON parameters V2",
			Method:         "POST",
			URL:            "/push",
			Body:           "{\"title\":\"title\",\"subtitle\":\"subtitle\",\"body\":\"body\",\"device_key\":\"" + key + "\"}",
			IsJson:         true,
			WantStatusCode: 200,
		},
	})

	// Incorrect push
	Endpoint(t, []APITestCase{
		{
			Name:           "GET push without key",
			Method:         "GET",
			URL:            "/body",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 400,
		},
		{
			Name:           "POST push without key",
			Method:         "POST",
			URL:            "/push",
			Body:           "title=title&subtitle=subtitle&body=body",
			IsJson:         false,
			WantStatusCode: 400,
		},
		{
			Name:           "POST JSON push without key",
			Method:         "POST",
			URL:            "/push",
			Body:           "body=body",
			IsJson:         true,
			WantStatusCode: 400,
		},
		{
			Name:           "GET push with too many parameters",
			Method:         "GET",
			URL:            "/" + key + "/title/subtitle/body/extra",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 404,
		},
	})
}

func TestCiphertext(t *testing.T) {
	Endpoint(t, []APITestCase{
		{
			Name:           "Send encrypted push",
			Method:         "GET",
			URL:            "/" + key + "/body?ciphertext=text&iv=01234567890123456",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "Send encrypted push, omit body",
			Method:         "GET",
			URL:            "/" + key + "?ciphertext=text",
			Body:           "",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST send encrypted push",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "ciphertext=text",
			IsJson:         false,
			WantStatusCode: 200,
		},
		{
			Name:           "POST send encrypted push V2",
			Method:         "POST",
			URL:            "/push",
			Body:           "{\"device_key\":\"" + key + "\",\"ciphertext\":\"text\"}",
			IsJson:         true,
			WantStatusCode: 200,
		},
	})
}

func TestBatchPush(t *testing.T) {
	Endpoint(t, []APITestCase{
		{
			Name:           "Batch Push",
			Method:         "POST",
			URL:            "/" + key,
			Body:           "{\"title\":\"title\",\"subtitle\":\"subtitle\",\"body\":\"body\",\"device_keys\":[\"" + key + "\",\"" + key + "\",\"" + key + "\"]}",
			IsJson:         true,
			WantStatusCode: 200,
		},
		{
			Name:           "Batch Push",
			Method:         "POST",
			URL:            "/push",
			Body:           "{\"title\":\"title\",\"subtitle\":\"subtitle\",\"body\":\"body\",\"device_keys\":[\"" + key + "\",\"" + key + "\",\"" + key + "\"]}",
			IsJson:         true,
			WantStatusCode: 200,
		},
		{
			Name:           "Batch Push",
			Method:         "POST",
			URL:            "/push",
			Body:           "{\"title\":\"title\",\"subtitle\":\"subtitle\",\"body\":\"body\",\"device_keys\": \"" + key + "," + key + "," + key + "\"}",
			IsJson:         true,
			WantStatusCode: 200,
		},
	})
}

func TestPushReturns500WhenMiPushFails(t *testing.T) {
	snapshot := snapshotFakeMiPushResponse()
	setFakeMiPushResponse(http.StatusOK, `{"result":"error","code":500,"description":"upstream failed"}`)
	t.Cleanup(func() {
		restoreFakeMiPushResponse(snapshot)
	})

	Endpoint(t, []APITestCase{
		{
			Name:           "POST V2 push returns 500 when MiPush errors",
			Method:         "POST",
			URL:            "/push",
			Body:           `{"title":"title","body":"body","device_key":"` + key + `"}`,
			IsJson:         true,
			WantStatusCode: 500,
		},
	})

	restoreFakeMiPushResponse(snapshot)

	Endpoint(t, []APITestCase{
		{
			Name:           "POST V2 push returns 200 after fake MiPush response restored",
			Method:         "POST",
			URL:            "/push",
			Body:           `{"title":"title","body":"body","device_key":"` + key + `"}`,
			IsJson:         true,
			WantStatusCode: 200,
		},
	})
}

func TestPushDoesNotClearRegistrationIDWhenMiPushFails(t *testing.T) {
	snapshot := snapshotFakeMiPushResponse()
	setFakeMiPushResponse(http.StatusOK, `{"result":"error","code":500,"description":"upstream failed"}`)
	t.Cleanup(func() {
		restoreFakeMiPushResponse(snapshot)
	})

	if _, err := db.SaveDeviceTokenByKey(key, testRegistrationID); err != nil {
		t.Fatalf("reset device token: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, "http://example.com/push", bytes.NewBufferString(`{"title":"title","body":"body","device_key":"`+key+`"}`))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusInternalServerError {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("want %d, got %d, res: %s", http.StatusInternalServerError, res.StatusCode, string(body))
	}

	deviceToken, err := db.DeviceTokenByKey(key)
	if err != nil {
		t.Fatalf("lookup device token: %v", err)
	}
	if deviceToken != testRegistrationID {
		t.Fatalf("want registration_id %q to be preserved, got %q", testRegistrationID, deviceToken)
	}
}

func TestPushDoesNotClearRegistrationIDWhenProviderReturns410BadDeviceToken(t *testing.T) {
	restorePushProvider := stubPushProviderForTest(func(msg *apns.PushMessage) (int, error) {
		return 410, errors.New("BadDeviceToken")
	})
	t.Cleanup(restorePushProvider)

	if _, err := db.SaveDeviceTokenByKey(key, testRegistrationID); err != nil {
		t.Fatalf("reset device token: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, "http://example.com/push", bytes.NewBufferString(`{"title":"title","body":"body","device_key":"`+key+`"}`))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusInternalServerError {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("want %d, got %d, res: %s", http.StatusInternalServerError, res.StatusCode, string(body))
	}

	deviceToken, err := db.DeviceTokenByKey(key)
	if err != nil {
		t.Fatalf("lookup device token: %v", err)
	}
	if deviceToken != testRegistrationID {
		t.Fatalf("want registration_id %q to be preserved after 410/BadDeviceToken, got %q", testRegistrationID, deviceToken)
	}
}

func TestRunServerReturnsErrorWhenMiPushConfigMissing(t *testing.T) {
	db = nil

	set := flagSetForTest(t, map[string]string{
		"mipush-app-secret":   "",
		"mipush-package-name": "",
		"mipush-base-url":     "https://example.invalid",
		"max-apns-client-count": "1",
	})
	ctx := cli.NewContext(nil, set, nil)

	if err := runServer(ctx); err == nil {
		t.Fatal("want runServer to fail fast when MiPush config is missing")
	}
}

type APITestCase struct {
	Name           string
	Method         string
	URL            string
	Body           string
	IsJson         bool
	WantStatusCode int
}

func NewServer() *fiber.App {
	fiberApp := fiber.New(fiber.Config{
		JSONEncoder: jsoniter.Marshal,
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			if e, ok := err.(*fiber.Error); ok {
				code = e.Code
			}
			return c.Status(code).JSON(CommonResp{
				Code:      code,
				Message:   err.Error(),
				Timestamp: time.Now().Unix(),
			})
		},
	})

	routerSetup(fiberApp)
	return fiberApp
}

func Endpoint(t *testing.T, tc []APITestCase) {
	for _, tt := range tc {
		t.Run(tt.Name, func(t *testing.T) {
			req, _ := http.NewRequest(tt.Method, "http://example.com"+tt.URL, bytes.NewBufferString(tt.Body))
			if tt.IsJson {
				req.Header.Set("Content-Type", "application/json")
			} else {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()

			if res.StatusCode != tt.WantStatusCode {
				body, _ := io.ReadAll(io.Reader(res.Body))
				t.Fatalf("want %d, got %d, res: %s", tt.WantStatusCode, res.StatusCode, string(body))
			}
		})
		// Prevent rate limiting by sending requests too quickly
		time.Sleep(100 * time.Millisecond)
	}
}

func newFakeMiPushServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := snapshotFakeMiPushResponse()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.statusCode)
		_, _ = w.Write([]byte(response.responseBody))
	}))
}

func snapshotFakeMiPushResponse() fakeMiPushResponse {
	fakeMiPushStateMu.Lock()
	defer fakeMiPushStateMu.Unlock()

	return fakeMiPushState
}

func setFakeMiPushResponse(statusCode int, responseBody string) {
	restoreFakeMiPushResponse(fakeMiPushResponse{
		statusCode:   statusCode,
		responseBody: responseBody,
	})
}

func restoreFakeMiPushResponse(response fakeMiPushResponse) {
	fakeMiPushStateMu.Lock()
	defer fakeMiPushStateMu.Unlock()

	fakeMiPushState = response
}

func stubPushProviderForTest(stub func(msg *apns.PushMessage) (int, error)) func() {
	original := pushMessageToProvider
	pushMessageToProvider = stub
	return func() {
		pushMessageToProvider = original
	}
}

func flagSetForTest(t *testing.T, values map[string]string) *flag.FlagSet {
	t.Helper()

	set := flag.NewFlagSet("test", flag.ContinueOnError)
	for _, flg := range getAppFlags() {
		if err := flg.Apply(set); err != nil {
			t.Fatalf("apply flag %q: %v", flg.Names()[0], err)
		}
	}
	for key, value := range values {
		if err := set.Set(key, value); err != nil {
			t.Fatalf("set flag %q: %v", key, err)
		}
	}
	return set
}
