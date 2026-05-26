package apns

import (
	"fmt"
	"strings"

	jsoniter "github.com/json-iterator/go"
)

func buildMiPushRequest(msg *PushMessage) (*miPushRequest, error) {
	configMu.RLock()
	packageName := miPushConfig.PackageName
	configMu.RUnlock()

	return buildMiPushRequestWithPackageName(msg, packageName)
}

func buildMiPushRequestWithPackageName(msg *PushMessage, packageName string) (*miPushRequest, error) {
	if msg == nil {
		return nil, fmt.Errorf("push message is nil")
	}

	if strings.TrimSpace(packageName) == "" {
		return nil, fmt.Errorf("mipush restricted package name is empty")
	}

	payloadMap := map[string]interface{}{
		"body":       msg.Body,
		"device_key": msg.DeviceKey,
		"id":         msg.Id,
		"sound":      msg.Sound,
		"subtitle":   msg.Subtitle,
		"title":      msg.Title,
	}

	for key, value := range msg.ExtParams {
		if isReservedMiPushPayloadKey(key) {
			continue
		}
		payloadMap[key] = value
	}

	payloadBytes, err := jsoniter.Marshal(payloadMap)
	if err != nil {
		return nil, err
	}

	return &miPushRequest{
		RegistrationID:        msg.DeviceToken,
		RestrictedPackageName: packageName,
		Title:                 msg.Title,
		Description:           msg.Body,
		Payload:               string(payloadBytes),
	}, nil
}

func isReservedMiPushPayloadKey(key string) bool {
	switch strings.ToLower(key) {
	case "device_key", "title", "subtitle", "body", "sound", "id":
		return true
	default:
		return false
	}
}
