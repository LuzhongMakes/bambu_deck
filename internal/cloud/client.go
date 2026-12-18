package cloud

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Session struct {
	UID          int64
	Username     string
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
	SavedAt      string
}

type LoginResult struct {
	Session         *Session
	RequiresCode    bool
	RequiresCaptcha bool
	Message         string
	CaptchaID       string
}

type Printer struct {
	Serial          string
	Name            string
	CloudName       string
	CloudNameSource string
	Model           string
	AccessCode      string
	Online          bool
	PrintStatus     string
	NozzleDiameter  *float64
	NozzleType      string
	CloudBind       map[string]any
}

type Client interface {
	SendCode(context.Context, string) error
	LoginWithPassword(context.Context, string, string) (LoginResult, error)
	LoginWithCode(context.Context, string, string) (LoginResult, error)
	FetchPrinters(context.Context, string) ([]Printer, error)
	FetchCurrentPrints(context.Context, string, map[string]map[string]any) (map[string]TaskInfo, error)
	FetchTasks(context.Context, string, string, string, int) (TaskHistory, error)
	ReprintTask(context.Context, string, TaskInfo, string, map[string]any) (map[string]any, error)
	DownloadMakerWorld3MF(context.Context, string, TaskInfo) ([]byte, error)
	FetchProfile(context.Context, string, string, string) (map[string]any, error)
	FetchFirmware(context.Context, string, string) (FirmwareInfo, error)
	FetchDeviceInfo(context.Context, string, string) (map[string]any, error)
	FetchCameraCredentials(context.Context, string, string) (map[string]any, error)
	FetchCameraCredentialsRaw(context.Context, string, string) (map[string]any, error)
	FetchNotifications(context.Context, string, string, bool) (map[string]any, error)
	FetchSlicerSettings(context.Context, string, string, string) (map[string]any, error)
	FetchSlicerResources(context.Context, string, string, string) (map[string]any, error)
	UpdateDeviceName(context.Context, string, string, string) error
}

func (c *HTTPClient) FetchTasks(ctx context.Context, accessToken string, deviceID string, after string, limit int) (TaskHistory, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	if strings.TrimSpace(deviceID) != "" {
		query.Set("deviceId", strings.ToUpper(strings.TrimSpace(deviceID)))
	}
	if strings.TrimSpace(after) != "" {
		query.Set("after", strings.TrimSpace(after))
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, "/v1/user-service/my/tasks?"+query.Encode(), accessToken, nil)
	if err != nil {
		return TaskHistory{}, err
	}
	return NormalizeTaskHistory(data), nil
}

func (c *HTTPClient) FetchFirmware(ctx context.Context, accessToken string, serial string) (FirmwareInfo, error) {
	endpoint := "/v1/iot-service/api/user/device/version?dev_id=" + url.QueryEscape(strings.ToUpper(strings.TrimSpace(serial)))
	data, _, err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil)
	if err != nil {
		return nil, err
	}
	return NormalizeFirmware(data, serial), nil
}

func (c *HTTPClient) UpdateDeviceName(ctx context.Context, accessToken string, serial string, name string) error {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return fmt.Errorf("打印机名称不能为空")
	}
	_, _, err := c.doJSON(ctx, http.MethodPatch, "/v1/iot-service/api/user/device/info", accessToken, map[string]any{
		"dev_id": strings.ToUpper(strings.TrimSpace(serial)), "name": cleanName,
	})
	return err
}

func (c *HTTPClient) FetchCurrentPrints(ctx context.Context, accessToken string, expectedPrints map[string]map[string]any) (map[string]TaskInfo, error) {
	expectedBySerial := make(map[string]map[string]any, len(expectedPrints))
	for serial, printData := range expectedPrints {
		expectedBySerial[strings.ToUpper(strings.TrimSpace(serial))] = printData
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, "/v1/iot-service/api/user/print?force=true", accessToken, nil)
	if err != nil {
		return nil, err
	}
	tasks := NormalizeCurrentPrints(data)
	needsHistory := false
	for serial, task := range tasks {
		expected := expectedBySerial[serial]
		if !TaskHasIdentity(task) || (TaskHasIdentity(expected) && !TaskMatchesPrint(task, expected)) {
			needsHistory = true
			break
		}
	}
	if len(tasks) > 0 && needsHistory {
		if history, historyErr := c.FetchTasks(ctx, accessToken, "", "", 50); historyErr == nil {
			tasks = MergeCurrentPrintsWithHistory(tasks, history.Tasks, expectedBySerial)
		}
	}
	for serial, task := range tasks {
		if !TaskNeedsProfile(task) {
			continue
		}
		profile, profileErr := c.FetchProfile(ctx, accessToken, cleanString(task["profile_id"]), cleanString(task["model_id"]))
		if profileErr != nil {
			continue
		}
		tasks[serial] = EnrichTaskFromProfile(task, profile)
	}
	return tasks, nil
}

func (c *HTTPClient) FetchProfile(ctx context.Context, accessToken string, profileID string, modelID string) (map[string]any, error) {
	endpoint := "/v1/iot-service/api/user/profile/" + url.PathEscape(strings.TrimSpace(profileID))
	if strings.TrimSpace(modelID) != "" {
		endpoint += "?model_id=" + url.QueryEscape(strings.TrimSpace(modelID))
	}
	data, _, err := c.doJSON(ctx, http.MethodGet, endpoint, accessToken, nil)
	return data, err
}

func (c *HTTPClient) DownloadMakerWorld3MF(ctx context.Context, accessToken string, task TaskInfo) ([]byte, error) {
	instanceID := cleanString(task["instance_id"])
	if instanceID == "" || instanceID == "0" {
		return nil, fmt.Errorf("该云历史任务没有 MakerWorld 工程文件")
	}
	endpoint := "/v1/design-service/instance/" + url.PathEscape(instanceID) + "/f3mf?type=download"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	response, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= http.StatusBadRequest {
		preview := data
		if len(preview) > 500 {
			preview = preview[:500]
		}
		return nil, fmt.Errorf("拓竹云请求失败 HTTP %d: %s", response.StatusCode, string(preview))
	}
	if isValid3MF(data) {
		return data, nil
	}
	if signedURL := findDownloadURL(data); signedURL != "" {
		signedReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		signedReq.Header.Set("Accept", "application/octet-stream")
		signedClient := &http.Client{Timeout: 180 * time.Second}
		signedResp, reqErr := signedClient.Do(signedReq)
		if reqErr != nil {
			return nil, reqErr
		}
		defer signedResp.Body.Close()
		signedData, readErr := io.ReadAll(io.LimitReader(signedResp.Body, 512<<20))
		if readErr != nil {
			return nil, readErr
		}
		if signedResp.StatusCode >= http.StatusBadRequest {
			preview := signedData
			if len(preview) > 500 {
				preview = preview[:500]
			}
			return nil, fmt.Errorf("拓竹云请求失败 HTTP %d: %s", signedResp.StatusCode, string(preview))
		}
		if isValid3MF(signedData) {
			return signedData, nil
		}
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("MakerWorld 工程文件为空")
	}
	preview := data
	if len(preview) > 300 {
		preview = preview[:300]
	}
	return nil, fmt.Errorf("MakerWorld 返回的内容不是有效 3MF/ZIP（%s）", strings.TrimSpace(strings.ReplaceAll(string(preview), "\n", " ")))
}

func isValid3MF(data []byte) bool {
	if len(data) < 4 || !bytes.HasPrefix(data, []byte("PK")) {
		return false
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, file := range reader.File {
		if strings.HasSuffix(strings.ToLower(file.Name), ".model") && file.UncompressedSize64 > 0 {
			return true
		}
	}
	return false
}

func findDownloadURL(data []byte) string {
	var payload any
	if err := json.Unmarshal(data, &payload); err != nil {
		return ""
	}
	return findDownloadURLValue(payload)
}

func findDownloadURLValue(value any) string {
	switch item := value.(type) {
	case map[string]any:
		for _, key := range []string{"download_url", "downloadUrl", "signed_url", "signedUrl", "file_url", "fileUrl", "url"} {
			if candidate := findDownloadURLValue(item[key]); candidate != "" {
				return candidate
			}
		}
		for _, nested := range item {
			if candidate := findDownloadURLValue(nested); candidate != "" {
				return candidate
			}
		}
	case []any:
		for _, nested := range item {
			if candidate := findDownloadURLValue(nested); candidate != "" {
				return candidate
			}
		}
	case string:
		candidate := strings.TrimSpace(item)
		parsed, err := url.Parse(candidate)
		if err == nil && parsed.Scheme == "https" && parsed.Host != "" {
			return candidate
		}
	}
	return ""
}

type HTTPClient struct {
	BaseURL string
	Client  *http.Client
}

func NewHTTPClient(baseURL string) *HTTPClient {
	return &HTTPClient{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Client:  &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *HTTPClient) SendCode(ctx context.Context, account string) error {
	account = strings.TrimSpace(account)
	if account == "" {
		return fmt.Errorf("请输入拓竹云账号")
	}
	endpoint := "/v1/user-service/user/sendsmscode"
	payload := map[string]any{"phone": account, "type": "codeLogin"}
	if strings.Contains(account, "@") {
		endpoint = "/v1/user-service/user/sendemail/code"
		payload = map[string]any{"email": account, "type": "codeLogin"}
	}
	_, _, err := c.doJSON(ctx, http.MethodPost, endpoint, "", payload)
	return err
}

func (c *HTTPClient) LoginWithCode(ctx context.Context, account string, code string) (LoginResult, error) {
	account = strings.TrimSpace(account)
	code = strings.TrimSpace(code)
	if account == "" || code == "" {
		return LoginResult{}, fmt.Errorf("请输入账号和验证码")
	}
	return c.login(ctx, map[string]any{
		"account": account,
		"code":    code,
	})
}

func (c *HTTPClient) LoginWithPassword(ctx context.Context, account string, password string) (LoginResult, error) {
	account = strings.TrimSpace(account)
	if account == "" || password == "" {
		return LoginResult{}, fmt.Errorf("请输入账号和密码")
	}
	return c.login(ctx, map[string]any{"account": account, "password": password, "apiError": ""})
}

func (c *HTTPClient) login(ctx context.Context, payload map[string]any) (LoginResult, error) {
	data, status, err := c.doJSONAllowError(ctx, http.MethodPost, "/v1/user-service/user/login", "", payload)
	if err != nil {
		return LoginResult{}, err
	}
	if captchaID := cleanString(data["captchaId"]); captchaID != "" {
		return LoginResult{
			RequiresCaptcha: true,
			CaptchaID:       captchaID,
			Message:         firstString(data["message"], data["error"], "需要完成拓竹人机验证"),
		}, nil
	}
	if status != http.StatusOK {
		return LoginResult{Message: failureMessage(status, data)}, nil
	}
	if loginType := cleanString(data["loginType"]); loginType == "verifyCode" || loginType == "tfa" {
		return LoginResult{RequiresCode: true, Message: "需要输入拓竹发送的验证码"}, nil
	}
	token := cleanString(data["accessToken"])
	if token == "" {
		return LoginResult{Message: "登录响应中没有 accessToken"}, nil
	}
	uid, username := identityFromJWT(token)
	if uid == 0 {
		uid, err = c.fetchAccountUID(ctx, token)
		if err != nil {
			return LoginResult{}, err
		}
	}
	if username == "" {
		username = fmt.Sprintf("u_%d", uid)
	}
	return LoginResult{
		Session: &Session{
			UID: uid, Username: username, AccessToken: token,
			RefreshToken: cleanString(data["refreshToken"]), ExpiresIn: int64Value(data["expiresIn"]),
			SavedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
		Message: "登录成功",
	}, nil
}

func (c *HTTPClient) FetchPrinters(ctx context.Context, accessToken string) ([]Printer, error) {
	data, _, err := c.doJSON(ctx, http.MethodGet, "/v1/iot-service/api/user/bind", accessToken, nil)
	if err != nil {
		return nil, err
	}
	items, _ := data["devices"].([]any)
	result := make([]Printer, 0, len(items))
	for _, item := range items {
		device, ok := item.(map[string]any)
		if !ok {
			continue
		}
		serial := strings.ToUpper(cleanString(device["dev_id"]))
		if serial == "" {
			continue
		}
		name, source := deviceName(device)
		bind := cloneMap(device)
		bind["bambu_deck_cloud_name"] = name
		bind["bambu_deck_name_source"] = source
		model := firstString(device["dev_product_name"], device["dev_model_name"], "unknown")
		result = append(result, Printer{
			Serial: serial, Name: firstString(name, serial), CloudName: name, CloudNameSource: source,
			Model: model, AccessCode: cleanString(device["dev_access_code"]), Online: boolValue(device["online"]),
			PrintStatus: cleanString(device["print_status"]), NozzleDiameter: optionalFloat(device["nozzle_diameter"]),
			NozzleType: cleanString(device["nozzle_type"]), CloudBind: bind,
		})
	}
	return result, nil
}

func (c *HTTPClient) fetchAccountUID(ctx context.Context, token string) (int64, error) {
	data, _, err := c.doJSON(ctx, http.MethodGet, "/v1/design-user-service/my/preference", token, nil)
	if err != nil {
		return 0, err
	}
	uid := int64Value(data["uid"])
	if uid <= 0 {
		return 0, fmt.Errorf("登录成功，但无法解析账号 UID")
	}
	return uid, nil
}

func (c *HTTPClient) doJSON(ctx context.Context, method string, endpoint string, token string, payload any) (map[string]any, int, error) {
	data, status, err := c.doJSONAllowError(ctx, method, endpoint, token, payload)
	if err != nil {
		return nil, status, err
	}
	if status >= http.StatusBadRequest {
		return nil, status, fmt.Errorf("%s", failureMessage(status, data))
	}
	return data, status, nil
}

func (c *HTTPClient) doJSONAllowError(ctx context.Context, method string, endpoint string, token string, payload any) (map[string]any, int, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+endpoint, body)
	if err != nil {
		return nil, 0, err
	}
	for key, value := range bambuHeaders() {
		req.Header.Set(key, value)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	limited, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, response.StatusCode, err
	}
	data := map[string]any{}
	if len(limited) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(limited))
		decoder.UseNumber()
		_ = decoder.Decode(&data)
	}
	return data, response.StatusCode, nil
}

func bambuHeaders() map[string]string {
	return map[string]string{
		"Accept": "application/json", "Content-Type": "application/json; charset=UTF-8",
		"User-Agent": "bambu_network_agent/01.09.05.01", "X-BBL-Client-Name": "OrcaSlicer",
		"X-BBL-Client-Type": "slicer", "X-BBL-Client-Version": "01.09.05.51",
		"X-BBL-Language": "zh-CN", "X-BBL-OS-Type": "linux", "X-BBL-Agent-Version": "01.09.05.01",
	}
}

func uidFromJWT(token string) int64 {
	uid, _ := identityFromJWT(token)
	return uid
}

// UsernameFromJWT recovers the cloud MQTT username without exposing the token.
func UsernameFromJWT(token string) string {
	_, username := identityFromJWT(token)
	return username
}

func identityFromJWT(token string) (int64, string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0, ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, ""
	}
	data := map[string]any{}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if decoder.Decode(&data) != nil {
		return 0, ""
	}
	username := cleanString(data["username"])
	if strings.HasPrefix(username, "u_") {
		uid, err := strconv.ParseInt(strings.TrimPrefix(username, "u_"), 10, 64)
		if err == nil && uid > 0 {
			return uid, username
		}
	}
	uid := int64Value(data["uid"])
	if uid > 0 {
		return uid, fmt.Sprintf("u_%d", uid)
	}
	return 0, ""
}

func deviceName(device map[string]any) (string, string) {
	for _, key := range []string{"name", "dev_name", "device_name", "nickname", "dev_nickname", "machine_name", "dev_alias", "alias"} {
		if value := cleanString(device[key]); value != "" {
			return value, key
		}
	}
	return "", ""
}

func failureMessage(status int, data map[string]any) string {
	return firstString(data["message"], data["error"], fmt.Sprintf("拓竹云请求失败 HTTP %d", status))
}

func cleanString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func firstString(values ...any) string {
	for _, value := range values {
		if result := cleanString(value); result != "" {
			return result
		}
	}
	return ""
}

func int64Value(value any) int64 {
	switch typed := value.(type) {
	case json.Number:
		result, _ := typed.Int64()
		return result
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		const maxExactInteger = float64(1<<53 - 1)
		if math.Trunc(typed) == typed && typed >= -maxExactInteger && typed <= maxExactInteger {
			return int64(typed)
		}
	case string:
		result, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return result
	}
	return 0
}

func optionalFloat(value any) *float64 {
	var result float64
	if _, err := fmt.Sscan(cleanString(value), &result); err != nil {
		return nil
	}
	return &result
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	default:
		return strings.EqualFold(cleanString(value), "true") || cleanString(value) == "1"
	}
}

func cloneMap(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}
