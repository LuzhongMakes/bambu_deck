package cloud

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

var sensitiveCloudKeys = []string{
	"access_code", "accesscode", "authorization", "authkey", "auth_key", "bind_code",
	"dev_access_code", "password", "passwd", "refresh_token", "secret", "stream_key",
	"stream_salt", "token",
}

func (c *HTTPClient) FetchDeviceInfo(ctx context.Context, accessToken string, serial string) (map[string]any, error) {
	query := url.Values{"device_id": {strings.ToUpper(strings.TrimSpace(serial))}}
	data, _, err := c.doJSON(ctx, http.MethodGet, "/v1/iot-service/api/user/device/info?"+query.Encode(), accessToken, nil)
	if err != nil {
		return nil, err
	}
	return publicCloudMap(data), nil
}

func (c *HTTPClient) FetchCameraCredentialsRaw(ctx context.Context, accessToken string, serial string) (map[string]any, error) {
	data, _, err := c.doJSON(ctx, http.MethodPost, "/v1/iot-service/api/user/ttcode", accessToken, map[string]any{
		"dev_id": strings.ToUpper(strings.TrimSpace(serial)),
	})
	return data, err
}

func (c *HTTPClient) FetchCameraCredentials(ctx context.Context, accessToken string, serial string) (map[string]any, error) {
	data, err := c.FetchCameraCredentialsRaw(ctx, accessToken, serial)
	if err != nil {
		return nil, err
	}
	return CameraCredentialsSummary(data), nil
}

func CameraCredentialsSummary(data map[string]any) map[string]any {
	ttcode := findCloudString(data, "ttcode", "uid")
	return map[string]any{
		"available":       ttcode != "",
		"type":            findCloudString(data, "type", "protocol"),
		"region":          findCloudString(data, "region"),
		"ttcode_hint":     maskCloudIdentifier(ttcode),
		"has_authkey":     findCloudString(data, "authkey", "auth_key") != "",
		"has_password":    findCloudString(data, "passwd", "password") != "",
		"has_stream_key":  findCloudString(data, "stream_key") != "",
		"has_stream_salt": findCloudString(data, "stream_salt") != "",
		"stream_count":    cloudCollectionCount(data["streams"]),
		"peer_count":      cloudCollectionCount(data["peers"]),
	}
}

func (c *HTTPClient) FetchNotifications(ctx context.Context, accessToken string, action string, unreadOnly bool) (map[string]any, error) {
	query := url.Values{}
	if clean := strings.TrimSpace(action); clean != "" {
		query.Set("action", clean)
	}
	if unreadOnly {
		query.Set("unread", "true")
	}
	endpoint := "/v1/iot-service/api/user/notification"
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil)
	if err != nil {
		return nil, err
	}
	return publicCloudMap(data), nil
}

func (c *HTTPClient) FetchSlicerSettings(ctx context.Context, accessToken string, version string, settingID string) (map[string]any, error) {
	endpoint := "/v1/iot-service/api/slicer/setting"
	if cleanID := strings.TrimSpace(settingID); cleanID != "" {
		endpoint += "/" + url.PathEscape(cleanID)
	} else if cleanVersion := strings.TrimSpace(version); cleanVersion != "" {
		endpoint += "?" + url.Values{"version": {cleanVersion}}.Encode()
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil)
	if err != nil {
		return nil, err
	}
	return publicCloudMap(data), nil
}

func (c *HTTPClient) FetchSlicerResources(ctx context.Context, accessToken string, resourceType string, version string) (map[string]any, error) {
	query := url.Values{}
	if clean := strings.TrimSpace(resourceType); clean != "" {
		query.Set("type", clean)
	}
	if clean := strings.TrimSpace(version); clean != "" {
		query.Set("version", clean)
	}
	endpoint := "/v1/iot-service/api/slicer/resource"
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil)
	if err != nil {
		return nil, err
	}
	return publicCloudMap(data), nil
}

func publicCloudMap(value map[string]any) map[string]any {
	public, _ := publicCloudValue(value, 0).(map[string]any)
	if public == nil {
		return map[string]any{}
	}
	return public
}

func publicCloudValue(value any, depth int) any {
	if depth >= 6 {
		return "[truncated]"
	}
	switch typed := value.(type) {
	case map[string]any:
		result := map[string]any{}
		count := 0
		for key, item := range typed {
			if count >= 100 {
				break
			}
			count++
			lowered := strings.ReplaceAll(strings.ToLower(key), "-", "_")
			if isSensitiveCloudKey(lowered) {
				if item == nil || cleanString(item) == "" {
					result[key] = item
				} else {
					result[key] = "[redacted]"
				}
				continue
			}
			result[key] = publicCloudValue(item, depth+1)
		}
		return result
	case []any:
		limit := len(typed)
		if limit > 100 {
			limit = 100
		}
		result := make([]any, 0, limit)
		for _, item := range typed[:limit] {
			result = append(result, publicCloudValue(item, depth+1))
		}
		return result
	case string:
		if len(typed) > 2000 {
			return typed[:2000] + "..."
		}
		return typed
	default:
		return value
	}
}

func isSensitiveCloudKey(key string) bool {
	for _, sensitive := range sensitiveCloudKeys {
		if strings.Contains(key, sensitive) {
			return true
		}
	}
	return false
}

func findCloudString(value any, keys ...string) string {
	switch typed := value.(type) {
	case map[string]any:
		for _, key := range keys {
			if result := cleanString(typed[key]); result != "" {
				return result
			}
		}
		for _, item := range typed {
			if result := findCloudString(item, keys...); result != "" {
				return result
			}
		}
	case []any:
		for _, item := range typed {
			if result := findCloudString(item, keys...); result != "" {
				return result
			}
		}
	}
	return ""
}

func maskCloudIdentifier(value string) string {
	clean := strings.TrimSpace(value)
	if clean == "" {
		return ""
	}
	if len(clean) <= 7 {
		return strings.Repeat("*", len(clean))
	}
	stars := len(clean) - 7
	if stars > 8 {
		stars = 8
	}
	return clean[:3] + strings.Repeat("*", stars) + clean[len(clean)-4:]
}

func cloudCollectionCount(value any) int {
	switch typed := value.(type) {
	case []any:
		return len(typed)
	case map[string]any:
		return len(typed)
	default:
		return 0
	}
}
