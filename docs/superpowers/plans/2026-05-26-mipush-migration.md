# BarkServer MiPush 迁移实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在不改变现有 Bark 风格服务端 API 的前提下，把底层 APNS 推送替换为 Xiaomi MiPush，并将代码改动集中在 `apns/` 与少量配置注入处。

**Architecture:** 保留 `route_register.go`、`route_push.go` 和现有数据库模型不变，继续使用 `apns.PushMessage` 与 `apns.Push()` 作为路由层兼容接口。通过在 `apns/` 内新增 MiPush 请求构建、HTTP 发送和测试注入点，把 APNS 传输替换为 MiPush HTTP API，同时保留向客户端透传 Bark 扩展字段的 payload。

**Tech Stack:** Go, Fiber, urfave/cli, net/http, jsoniter, MiPush HTTP API, Go testing

---

## 文件结构与职责

### 预计修改文件

- `main.go`
  - 增加 MiPush 运行时配置项
  - 在启动阶段把配置注入 `apns` 包
- `apns/apns.go`
  - 保留 `PushMessage`、`Push()`、`ReCreateAPNS()` 对外签名
  - 切除 APNS 专属实现
  - 作为兼容入口调用 MiPush 发送逻辑
- `route_push.go`
  - 仅在必要时删除 APNS 专属失效 token 清理逻辑
  - 其余逻辑尽量不动
- `README.md`
  - 说明这是 MiPush 版服务端所需环境变量与运行方式

### 预计新增文件

- `apns/mipush.go`
  - MiPush 配置、HTTP client 池、发送逻辑
- `apns/mipush_types.go`
  - MiPush 请求体、响应体、payload 结构
- `apns/mipush_payload.go`
  - Bark 参数到 MiPush 可见字段与 payload 的映射逻辑
- `apns/mipush_test.go`
  - MiPush 传输层与 payload 映射测试
- `apns/test_helpers_test.go`
  - 测试用 fake sender / fake server 辅助代码

### 预计不修改文件

- `route_register.go`
- `route_mcp.go`
- `database/*`
- `router.go`

## 任务 1：先建立 MiPush 配置注入与测试接缝

**Files:**
- Modify: `main.go`
- Modify: `apns/apns.go`
- Create: `apns/mipush.go`
- Test: `apns/mipush_test.go`

- [ ] **Step 1: 写失败测试，定义缺失的配置与测试注入接口**

```go
package apns

import "testing"

func TestConfigureMiPushStoresSettings(t *testing.T) {
	configureMiPush(MiPushConfig{
		AppSecret:          "secret-value",
		PackageName:        "com.example.app",
		BaseURL:            "https://example.invalid",
		MaxClientCount:     3,
		RequestTimeoutSecs: 5,
	})

	if miPushConfig.AppSecret != "secret-value" {
		t.Fatalf("want app secret stored")
	}
	if miPushConfig.PackageName != "com.example.app" {
		t.Fatalf("want package name stored")
	}
	if miPushConfig.BaseURL != "https://example.invalid" {
		t.Fatalf("want base url stored")
	}
	if cap(miPushClients) != 3 {
		t.Fatalf("want client pool size 3, got %d", cap(miPushClients))
	}
}
```

- [ ] **Step 2: 运行测试，确认当前失败**

Run: `go test ./apns -run TestConfigureMiPushStoresSettings -v`

Expected:

- `undefined: configureMiPush`
- `undefined: MiPushConfig`

如果当前环境里 `go` 不在 PATH，先记录阻塞信息，然后在具备 Go 工具链的环境执行同样命令。当前工作区里直接运行 `go test ./...` 的结果是 `go` 命令不存在，因此后续执行阶段需要先补足 Go 环境。

- [ ] **Step 3: 在 `apns/mipush.go` 增加最小配置结构与 client 池初始化**

```go
package apns

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

type MiPushConfig struct {
	AppSecret          string
	PackageName        string
	BaseURL            string
	MaxClientCount     int
	RequestTimeoutSecs int
}

var (
	miPushConfig  MiPushConfig
	miPushClients chan *http.Client
	configMu      sync.RWMutex
)

func configureMiPush(cfg MiPushConfig) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.xmpush.xiaomi.com"
	}
	if cfg.MaxClientCount < 1 {
		cfg.MaxClientCount = 1
	}
	if cfg.RequestTimeoutSecs < 1 {
		cfg.RequestTimeoutSecs = 10
	}

	configMu.Lock()
	defer configMu.Unlock()

	miPushConfig = cfg
	miPushClients = make(chan *http.Client, cfg.MaxClientCount)
	for i := 0; i < cfg.MaxClientCount; i++ {
		miPushClients <- &http.Client{Timeout: time.Duration(cfg.RequestTimeoutSecs) * time.Second}
	}
}

func ReCreateAPNS(maxClientCount int) error {
	configMu.RLock()
	cfg := miPushConfig
	configMu.RUnlock()

	cfg.MaxClientCount = maxClientCount
	configureMiPush(cfg)
	if cfg.MaxClientCount < 1 {
		return fmt.Errorf("invalid number of clients")
	}
	return nil
}
```

- [ ] **Step 4: 在 `main.go` 增加新的 flags/env，并在启动时注入配置**

```go
&cli.StringFlag{
	Name:    "mipush-app-secret",
	Usage:   "Xiaomi MiPush app secret",
	EnvVars: []string{"BARK_SERVER_MIPUSH_APP_SECRET"},
	Value:   "",
},
&cli.StringFlag{
	Name:    "mipush-package-name",
	Usage:   "Xiaomi MiPush restricted package name",
	EnvVars: []string{"BARK_SERVER_MIPUSH_PACKAGE_NAME"},
	Value:   "",
},
&cli.StringFlag{
	Name:    "mipush-base-url",
	Usage:   "Xiaomi MiPush API base URL",
	EnvVars: []string{"BARK_SERVER_MIPUSH_BASE_URL"},
	Value:   "https://api.xmpush.xiaomi.com",
},
```

并在 `runServer` 最前面注入：

```go
func runServer(c *cli.Context) error {
	apns.ConfigureMiPush(
		c.String("mipush-app-secret"),
		c.String("mipush-package-name"),
		c.String("mipush-base-url"),
		c.Int("max-apns-client-count"),
	)

	network := determineNetwork(c)
	fiberApp := createFiberApp(c, network)
	setupRouter(c, fiberApp)
	initializeDatabase(c)
	setupGracefulShutdown(fiberApp)
	return startServer(c, fiberApp, network)
}
```

为减少暴露面，最终实现可采用公开包装函数：

```go
func ConfigureMiPush(appSecret, packageName, baseURL string, maxClientCount int) {
	configureMiPush(MiPushConfig{
		AppSecret:      appSecret,
		PackageName:    packageName,
		BaseURL:        baseURL,
		MaxClientCount: maxClientCount,
	})
}
```

- [ ] **Step 5: 重新运行测试确认通过**

Run: `go test ./apns -run TestConfigureMiPushStoresSettings -v`

Expected:

- `PASS`

- [ ] **Step 6: 提交**

本仓库当前约束是不主动提交。执行阶段跳过 `git commit`，只保留工作区改动供用户确认。

## 任务 2：先用测试锁定 Bark 到 MiPush 的字段映射

**Files:**
- Create: `apns/mipush_types.go`
- Create: `apns/mipush_payload.go`
- Test: `apns/mipush_test.go`

- [ ] **Step 1: 写失败测试，定义最小字段映射行为**

```go
func TestBuildMiPushRequestMapsVisibleFieldsAndPayload(t *testing.T) {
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

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(req.Payload), &payload); err != nil {
		t.Fatalf("payload should be json: %v", err)
	}
	if payload["subtitle"] != "sub" {
		t.Fatalf("want subtitle in payload")
	}
	if payload["url"] != "https://example.com" {
		t.Fatalf("want url preserved in payload")
	}
	if payload["delete"] != "1" {
		t.Fatalf("want delete preserved in payload")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./apns -run TestBuildMiPushRequestMapsVisibleFieldsAndPayload -v`

Expected:

- `undefined: buildMiPushRequest`

- [ ] **Step 3: 新增 MiPush 请求与 payload 结构**

`apns/mipush_types.go`

```go
package apns

type miPushRequest struct {
	RegistrationID        string `json:"registration_id"`
	RestrictedPackageName string `json:"restricted_package_name"`
	Title                 string `json:"title,omitempty"`
	Description           string `json:"description,omitempty"`
	Payload               string `json:"payload,omitempty"`
	PassThrough           int    `json:"pass_through,omitempty"`
}

type miPushResponse struct {
	Result      string `json:"result"`
	Code        int    `json:"code"`
	Description string `json:"description"`
	Data        string `json:"data"`
	Info        string `json:"info"`
}
```

`apns/mipush_payload.go`

```go
package apns

import jsoniter "github.com/json-iterator/go"

func buildMiPushRequest(msg *PushMessage) (*miPushRequest, error) {
	payloadMap := map[string]interface{}{
		"device_key": msg.DeviceKey,
		"title":      msg.Title,
		"subtitle":   msg.Subtitle,
		"body":       msg.Body,
		"sound":      msg.Sound,
		"id":         msg.Id,
	}

	for k, v := range msg.ExtParams {
		payloadMap[k] = v
	}

	payloadBytes, err := jsoniter.Marshal(payloadMap)
	if err != nil {
		return nil, err
	}

	configMu.RLock()
	cfg := miPushConfig
	configMu.RUnlock()

	return &miPushRequest{
		RegistrationID:        msg.DeviceToken,
		RestrictedPackageName: cfg.PackageName,
		Title:                 msg.Title,
		Description:           msg.Body,
		Payload:               string(payloadBytes),
	}, nil
}
```

- [ ] **Step 4: 重新运行映射测试**

Run: `go test ./apns -run TestBuildMiPushRequestMapsVisibleFieldsAndPayload -v`

Expected:

- `PASS`

- [ ] **Step 5: 增加空消息与扩展字段透传测试**

```go
func TestBuildMiPushRequestKeepsCiphertextOnlyMessage(t *testing.T) {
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
		t.Fatalf("want fallback body preserved")
	}
	if !strings.Contains(req.Payload, "ciphertext") {
		t.Fatalf("want ciphertext preserved in payload")
	}
}
```

- [ ] **Step 6: 运行相关测试**

Run: `go test ./apns -run 'TestBuildMiPushRequest' -v`

Expected:

- 所有 `TestBuildMiPushRequest*` 用例通过

## 任务 3：把 `apns.Push()` 切换到 MiPush HTTP 发送

**Files:**
- Modify: `apns/apns.go`
- Modify: `apns/mipush.go`
- Test: `apns/mipush_test.go`

- [ ] **Step 1: 写失败测试，锁定 HTTP 请求格式与鉴权头**

```go
func TestPushSendsMiPushHTTPRequest(t *testing.T) {
	var capturedAuth string
	var capturedForm url.Values

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm error: %v", err)
		}
		capturedForm = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","code":0,"description":"成功","data":"{\"id\":\"m-1\"}"}`))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-123",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := Push(&PushMessage{
		DeviceToken: "reg-123",
		DeviceKey:   "device-key-1",
		Title:       "hello",
		Body:        "world",
		Sound:       "1107.caf",
		ExtParams:   map[string]interface{}{},
	})
	if err != nil {
		t.Fatalf("Push error: %v", err)
	}
	if code != 200 {
		t.Fatalf("want 200, got %d", code)
	}
	if capturedAuth != "key=secret-123" {
		t.Fatalf("want auth header set, got %q", capturedAuth)
	}
	if capturedForm.Get("registration_id") != "reg-123" {
		t.Fatalf("want registration_id form field")
	}
	if capturedForm.Get("restricted_package_name") != "com.example.app" {
		t.Fatalf("want package name form field")
	}
}
```

- [ ] **Step 2: 运行测试确认当前失败**

Run: `go test ./apns -run TestPushSendsMiPushHTTPRequest -v`

Expected:

- 当前仍会走旧 APNS 逻辑，测试失败或请求没有命中 fake server

- [ ] **Step 3: 用最小改动替换 `apns.Push()` 内部实现**

`apns/apns.go`

```go
package apns

import "fmt"

type PushMessage struct {
	Id          string                 `form:"id,omitempty" json:"id,omitempty" xml:"id,omitempty" query:"id,omitempty"`
	DeviceToken string                 `form:"-" json:"-" xml:"-" query:"-"`
	DeviceKey   string                 `form:"device_key,omitempty" json:"device_key,omitempty" xml:"device_key,omitempty" query:"device_key,omitempty"`
	Subtitle    string                 `form:"subtitle,omitempty" json:"subtitle,omitempty" xml:"subtitle,omitempty" query:"subtitle,omitempty"`
	Title       string                 `form:"title,omitempty" json:"title,omitempty" xml:"title,omitempty" query:"title,omitempty"`
	Body        string                 `form:"body,omitempty" json:"body,omitempty" xml:"body,omitempty" query:"body,omitempty"`
	Sound       string                 `form:"sound,omitempty" json:"sound,omitempty" xml:"sound,omitempty" query:"sound,omitempty"`
	ExtParams   map[string]interface{} `form:"ext_params,omitempty" json:"ext_params,omitempty" xml:"ext_params,omitempty" query:"ext_params,omitempty"`
}

func (p PushMessage) IsEmptyAlert() bool {
	return p.Title == "" && p.Body == "" && p.Subtitle == ""
}

func (p PushMessage) IsDelete() bool {
	val := p.ExtParams["delete"]
	return val == "1" || val == 1 || val == 1.0
}

func Push(msg *PushMessage) (int, error) {
	if msg == nil {
		return 500, fmt.Errorf("push message is nil")
	}
	return sendMiPush(msg)
}
```

`apns/mipush.go`

```go
func sendMiPush(msg *PushMessage) (int, error) {
	reqBody, err := buildMiPushRequest(msg)
	if err != nil {
		return 500, err
	}

	form := url.Values{}
	form.Set("registration_id", reqBody.RegistrationID)
	form.Set("restricted_package_name", reqBody.RestrictedPackageName)
	form.Set("title", reqBody.Title)
	form.Set("description", reqBody.Description)
	form.Set("payload", reqBody.Payload)

	configMu.RLock()
	cfg := miPushConfig
	configMu.RUnlock()

	client := <-miPushClients
	defer func() { miPushClients <- client }()

	req, err := http.NewRequest(http.MethodPost, cfg.BaseURL+"/v3/message/regid", strings.NewReader(form.Encode()))
	if err != nil {
		return 500, err
	}
	req.Header.Set("Authorization", "key="+cfg.AppSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return 500, err
	}
	defer resp.Body.Close()

	var result miPushResponse
	if err := jsoniter.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 500, err
	}
	if result.Code != 0 || result.Result != "ok" {
		return 500, fmt.Errorf("mipush failed: code=%d description=%s", result.Code, result.Description)
	}

	return 200, nil
}
```

- [ ] **Step 4: 重新运行 HTTP 发送测试**

Run: `go test ./apns -run TestPushSendsMiPushHTTPRequest -v`

Expected:

- `PASS`

- [ ] **Step 5: 增加 MiPush 返回错误时的失败测试**

```go
func TestPushReturnsErrorWhenMiPushRejectsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"error","code":70000001,"description":"invalid target"}`))
	}))
	defer server.Close()

	configureMiPush(MiPushConfig{
		AppSecret:      "secret-123",
		PackageName:    "com.example.app",
		BaseURL:        server.URL,
		MaxClientCount: 1,
	})

	code, err := Push(&PushMessage{
		DeviceToken: "reg-invalid",
		DeviceKey:   "device-key-1",
		Title:       "hello",
		Body:        "world",
		Sound:       "1107.caf",
		ExtParams:   map[string]interface{}{},
	})
	if err == nil {
		t.Fatalf("want error")
	}
	if code != 500 {
		t.Fatalf("want 500, got %d", code)
	}
}
```

- [ ] **Step 6: 运行 MiPush 传输层所有测试**

Run: `go test ./apns -v`

Expected:

- `PASS`

## 任务 4：更新路由层集成测试，摆脱真实 APNS token 依赖

**Files:**
- Modify: `push_test.go`
- Create: `apns/test_helpers_test.go`
- Test: `push_test.go`

- [ ] **Step 1: 写失败测试，先定义测试环境可配置的 MiPush 假服务**

在 `push_test.go` 里把硬编码 panic 前提改成测试 server 注入：

```go
func TestMain(m *testing.M) {
	db = database.NewMemBase()
	db.SaveDeviceTokenByKey(key, "test-registration-id")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","code":0,"description":"成功","data":"{\"id\":\"m-1\"}"}`))
	}))
	defer server.Close()

	apns.ConfigureMiPush("test-secret", "com.example.app", server.URL, 1)

	app = NewServer()
	m.Run()
}
```

这一步先让测试编译失败，暴露当前 `push_test.go` 对真实 token 的硬依赖。

- [ ] **Step 2: 运行一条路由测试确认当前失败**

Run: `go test . -run TestPushTitleAndBody -v`

Expected:

- 当前实现仍依赖原 `deviceToken` 常量或缺失 `httptest`、`ConfigureMiPush`

- [ ] **Step 3: 删除真实 token 依赖，改为 fake MiPush server**

`push_test.go`

```go
const (
	key = "MemoryBaseKey"
)

var app *fiber.App

func TestMain(m *testing.M) {
	db = database.NewMemBase()
	_, _ = db.SaveDeviceTokenByKey(key, "test-registration-id")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","code":0,"description":"成功","data":"{\"id\":\"m-1\"}"}`))
	}))
	defer server.Close()

	apns.ConfigureMiPush("test-secret", "com.example.app", server.URL, 1)
	app = NewServer()
	m.Run()
}
```

并删除：

```go
const (
	deviceToken = ""
	key         = "MemoryBaseKey"
)
```

以及：

```go
if deviceToken == "" {
	panic("deviceToken is not set")
}
db.SaveDeviceTokenByKey(key, deviceToken)
```

- [ ] **Step 4: 修正注册相关用例，让其使用测试 registration id**

把以下 URL：

```go
"/register?devicetoken=" + deviceToken
"/register?key=" + key + "&devicetoken=" + deviceToken
```

改成：

```go
"/register?devicetoken=test-registration-id"
"/register?key=" + key + "&devicetoken=test-registration-id"
```

- [ ] **Step 5: 运行路由测试**

Run: `go test . -run 'TestRegister|TestPushTitleAndBody|TestCiphertext|TestBatchPush' -v`

Expected:

- 所有现有路由测试通过
- 不再依赖真实 APNS token 或真实网络

- [ ] **Step 6: 增加一条失败路径集成测试，确保 MiPush 错误会返回失败**

```go
func TestPushReturnsServerErrorWhenMiPushFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"error","code":70000001,"description":"invalid target"}`))
	}))
	defer server.Close()

	apns.ConfigureMiPush("test-secret", "com.example.app", server.URL, 1)

	req, _ := http.NewRequest(http.MethodPost, "/push", bytes.NewBufferString(`{"title":"title","body":"body","device_key":"`+key+`"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 500 {
		t.Fatalf("want 500, got %d", res.StatusCode)
	}
}
```

- [ ] **Step 7: 运行包级测试**

Run: `go test . -v`

Expected:

- `PASS`

## 任务 5：移除 APNS 专属失效 token 清理假设

**Files:**
- Modify: `route_push.go`
- Test: `push_test.go`

- [ ] **Step 1: 写失败测试，锁定“失败时不自动清空 token”行为**

```go
func TestPushFailureDoesNotDeleteStoredRegistrationID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"error","code":70000001,"description":"invalid target"}`))
	}))
	defer server.Close()

	apns.ConfigureMiPush("test-secret", "com.example.app", server.URL, 1)
	_, _ = db.SaveDeviceTokenByKey(key, "keep-registration-id")

	req, _ := http.NewRequest(http.MethodPost, "/push", bytes.NewBufferString(`{"title":"title","body":"body","device_key":"`+key+`"}`))
	req.Header.Set("Content-Type", "application/json")
	_, _ = app.Test(req)

	token, err := db.DeviceTokenByKey(key)
	if err != nil {
		t.Fatalf("want token still present: %v", err)
	}
	if token != "keep-registration-id" {
		t.Fatalf("want token preserved, got %q", token)
	}
}
```

- [ ] **Step 2: 运行测试确认当前失败**

Run: `go test . -run TestPushFailureDoesNotDeleteStoredRegistrationID -v`

Expected:

- 如果 `route_push.go` 仍保留 APNS 专属 `410/BadDeviceToken` 清理逻辑，测试失败

- [ ] **Step 3: 在 `route_push.go` 删除 APNS 专属自动清理分支**

把：

```go
// Invalid token, delete it from database.
if code == 410 || (code == 400 && strings.Contains(err.Error(), "BadDeviceToken")) {
	_, _ = db.SaveDeviceTokenByKey(msg.DeviceKey, "")
}
if err != nil {
	return 500, fmt.Errorf("push failed: %v", err)
}
```

改成：

```go
if err != nil {
	return 500, fmt.Errorf("push failed: %v", err)
}
```

如仍需要 `strings` 包，只保留实际引用；若没有其他引用，顺带删除未使用 import。

- [ ] **Step 4: 重新运行失败保留 token 测试**

Run: `go test . -run TestPushFailureDoesNotDeleteStoredRegistrationID -v`

Expected:

- `PASS`

- [ ] **Step 5: 回归运行路由测试**

Run: `go test . -run 'TestRegister|TestPushTitleAndBody|TestCiphertext|TestBatchPush|TestPushFailure' -v`

Expected:

- 全部通过

## 任务 6：补运行文档与迁移说明

**Files:**
- Modify: `README.md`
- Modify: `docs/superpowers/specs/2026-05-26-mipush-migration-design.md`

- [ ] **Step 1: 写文档改动，明确本分支的运行前提**

在 `README.md` 顶部加入简短说明：

```md
## MiPush 版说明

本分支服务端已将底层推送通道从 APNS 改为 Xiaomi MiPush，但继续保留 Bark 风格接口：

- `/register`
- `/push`
- `/mcp`

注册时上传的 `device_token` 在本分支中表示 Xiaomi MiPush `registration_id`。
```

- [ ] **Step 2: 在 README 增加环境变量说明**

```md
### MiPush Configuration

Required environment variables:

- `BARK_SERVER_MIPUSH_APP_SECRET`
- `BARK_SERVER_MIPUSH_PACKAGE_NAME`

Optional:

- `BARK_SERVER_MIPUSH_BASE_URL` default: `https://api.xmpush.xiaomi.com`

Existing variable still reused:

- `BARK_SERVER_MAX_APNS_CLIENT_COUNT`
  - In this branch it controls MiPush HTTP client pool size.
```

- [ ] **补充说明：同步到设计/README 的中文运行语义**

本分支对外仍保留 Bark 风格接口：

- `/register`
- `/push`
- `/mcp`

其中 `/register` 上传的 `device_token` 在本分支表示 Xiaomi MiPush `registration_id`。

部署时至少需要配置：

- `BARK_SERVER_MIPUSH_APP_SECRET`
- `BARK_SERVER_MIPUSH_PACKAGE_NAME`

可选配置：

- `BARK_SERVER_MIPUSH_BASE_URL`，默认 `https://api.xmpush.xiaomi.com`
- `BARK_SERVER_MAX_APNS_CLIENT_COUNT` 继续沿用旧命名，但在本分支表示 MiPush HTTP client pool size

- [ ] **Step 3: 补一个运行示例**

```sh
./bark-server \
  --addr 0.0.0.0:8080 \
  --data ./bark-data \
  --mipush-app-secret YOUR_APP_SECRET \
  --mipush-package-name com.example.app
```

- [ ] **Step 4: 运行文档相关检查**

Run: `git diff -- README.md docs/superpowers/specs/2026-05-26-mipush-migration-design.md`

Expected:

- 只出现 MiPush 配置与行为说明
- 不出现与设计文档冲突的描述

## 任务 7：完整回归验证

**Files:**
- Test: `apns/mipush_test.go`
- Test: `push_test.go`
- Test: `route_register.go` 相关路径通过现有测试覆盖

- [ ] **Step 1: 运行 `apns` 包测试**

Run: `go test ./apns -v`

Expected:

- `PASS`

- [ ] **Step 2: 运行主包测试**

Run: `go test . -v`

Expected:

- `PASS`

- [ ] **Step 3: 运行全量测试**

Run: `go test ./...`

Expected:

- 所有测试通过

注：当前环境里 `go` 不在 PATH，因此如果执行阶段仍是同一环境，需要先安装或配置 Go 工具链后再运行这些命令。

- [ ] **Step 4: 检查改动边界**

Run: `git diff --stat`

Expected:

- 改动集中在 `apns/`、`main.go`、`push_test.go`、`README.md`
- 不应出现 `route_register.go`、`database/*`、`route_mcp.go` 的无关改动

- [ ] **Step 5: 人工检查对外兼容性**

人工确认以下结论与实现一致：

- `/register` 参数名未变
- `/push` 参数名未变
- `device_token` 仅改变业务含义，不改变接口字段名
- `device_key` / `device_keys` 行为未变
- Bark 扩展字段通过 payload 保留

## 计划自检

### Spec 覆盖检查

- 外部 API 兼容：由任务 4、任务 7 覆盖
- 单应用 MiPush 配置：由任务 1 覆盖
- `apns` 兼容壳替换：由任务 2、任务 3 覆盖
- Bark 扩展字段保留：由任务 2 覆盖
- 不自动删 token：由任务 5 覆盖
- 文档更新：由任务 6 覆盖

### Placeholder 检查

- 计划中没有 `TODO`、`TBD`、`implement later`
- 每个代码步骤都给出明确文件和代码片段
- 每个测试步骤都给出精确命令和预期

### 类型与命名一致性检查

- 配置入口统一使用 `ConfigureMiPush` / `configureMiPush`
- 请求构建统一使用 `buildMiPushRequest`
- 发送入口统一使用 `sendMiPush`
- 路由层兼容接口保留 `Push(*PushMessage)` 与 `ReCreateAPNS(int) error`
