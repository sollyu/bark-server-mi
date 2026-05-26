package apns

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	jsoniter "github.com/json-iterator/go"
)

const (
	defaultMiPushBaseURL  = "https://api.xmpush.xiaomi.com"
	defaultMiPushTimeout  = 10 * time.Second
	defaultMiPushPoolSize = 1
)

type MiPushConfig struct {
	AppSecret      string
	PackageName    string
	BaseURL        string
	MaxClientCount int
}

var (
	configMu      sync.RWMutex
	miPushConfig  = normalizeMiPushConfig(MiPushConfig{})
	miPushClients = newMiPushClientPool(defaultMiPushPoolSize)
)

func ConfigureMiPush(appSecret, packageName, baseURL string, maxClientCount int) {
	configureMiPush(MiPushConfig{
		AppSecret:      appSecret,
		PackageName:    packageName,
		BaseURL:        baseURL,
		MaxClientCount: maxClientCount,
	})
}

func ValidateMiPushConfig() error {
	configMu.RLock()
	cfg := miPushConfig
	configMu.RUnlock()

	if strings.TrimSpace(cfg.AppSecret) == "" {
		return fmt.Errorf("mipush app secret is empty")
	}
	if strings.TrimSpace(cfg.PackageName) == "" {
		return fmt.Errorf("mipush package name is empty")
	}
	return nil
}

func configureMiPush(cfg MiPushConfig) {
	cfg = normalizeMiPushConfig(cfg)

	configMu.Lock()
	defer configMu.Unlock()

	miPushConfig = cfg
	miPushClients = newMiPushClientPool(cfg.MaxClientCount)
}

func reconfigureMiPushClientPool(maxClientCount int) {
	configMu.Lock()
	defer configMu.Unlock()

	cfg := normalizeMiPushConfig(miPushConfig)
	cfg.MaxClientCount = maxClientCount
	cfg = normalizeMiPushConfig(cfg)

	miPushConfig = cfg
	miPushClients = newMiPushClientPool(cfg.MaxClientCount)
}

func normalizeMiPushConfig(cfg MiPushConfig) MiPushConfig {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultMiPushBaseURL
	}
	if cfg.MaxClientCount < 1 {
		cfg.MaxClientCount = defaultMiPushPoolSize
	}
	return cfg
}

func newMiPushClientPool(maxClientCount int) chan *http.Client {
	clients := make(chan *http.Client, maxClientCount)
	for i := 0; i < maxClientCount; i++ {
		clients <- &http.Client{Timeout: defaultMiPushTimeout}
	}
	return clients
}

func sendMiPush(msg *PushMessage) (int, error) {
	configMu.RLock()
	cfg := miPushConfig
	clientPool := miPushClients
	requestBody, err := buildMiPushRequestWithPackageName(msg, cfg.PackageName)
	configMu.RUnlock()
	if err != nil {
		return 500, err
	}

	form := url.Values{}
	form.Set("regid", requestBody.RegistrationID)
	form.Set("registration_id", requestBody.RegistrationID)
	form.Set("restricted_package_name", requestBody.RestrictedPackageName)
	if requestBody.Title != "" {
		form.Set("title", requestBody.Title)
	}
	if requestBody.Description != "" {
		form.Set("description", requestBody.Description)
	}
	if requestBody.Payload != "" {
		form.Set("payload", requestBody.Payload)
	}
	if requestBody.PassThrough != 0 {
		form.Set("pass_through", strconv.Itoa(requestBody.PassThrough))
	}

	client := <-clientPool
	defer func() {
		clientPool <- client
	}()

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.BaseURL, "/")+"/v3/message/regid", strings.NewReader(form.Encode()))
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

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return 500, fmt.Errorf("mipush read response status=%d: %w", resp.StatusCode, err)
	}
	bodySummary := summarizeMiPushBody(bodyBytes)
	if resp.StatusCode != http.StatusOK {
		return 500, fmt.Errorf("mipush http status=%d body=%s", resp.StatusCode, bodySummary)
	}

	var miResp miPushResponse
	if err := jsoniter.Unmarshal(bodyBytes, &miResp); err != nil {
		return 500, fmt.Errorf("mipush decode status=%d body=%s: %w", resp.StatusCode, bodySummary, err)
	}
	if miResp.Result != "ok" || miResp.Code != 0 {
		return 500, fmt.Errorf("mipush error status=%d result=%s code=%d description=%s body=%s", resp.StatusCode, miResp.Result, miResp.Code, miResp.Description, bodySummary)
	}

	return 200, nil
}

func summarizeMiPushBody(body []byte) string {
	const maxBodySummary = 256

	summary := strings.TrimSpace(string(body))
	if summary == "" {
		return `""`
	}
	if len(summary) > maxBodySummary {
		return summary[:maxBodySummary] + "..."
	}
	return summary
}
