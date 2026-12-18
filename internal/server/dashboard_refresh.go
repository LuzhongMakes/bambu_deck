package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"bambu-deck-go/internal/cloud"
	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
)

type cloudTaskCacheEntry struct {
	tasks      map[string]cloud.TaskInfo
	errorText  string
	contextKey string
	expiresAt  time.Time
}

func (s *Server) startGlobalAutoRefresh() func() {
	if !s.cfg.GlobalAutoRefreshEnabled {
		return func() {}
	}
	interval := s.cfg.GlobalAutoRefreshInterval
	if interval < 30*time.Second {
		interval = 30 * time.Second
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				s.scheduleDashboardRefresh("__all__", false)
				timer.Reset(interval)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

func (s *Server) scheduleDashboardRefresh(group string, force bool) bool {
	key := strings.TrimSpace(group)
	if key == "" {
		key = "__all__"
	}
	s.refreshMu.Lock()
	if _, exists := s.refreshingGroups[key]; exists {
		s.refreshMu.Unlock()
		return false
	}
	s.refreshingGroups[key] = struct{}{}
	s.refreshMu.Unlock()
	go s.runDashboardRefresh(key, force)
	return true
}

func (s *Server) runDashboardRefresh(group string, requestedForce ...bool) {
	force := len(requestedForce) > 0 && requestedForce[0]
	defer func() {
		s.refreshMu.Lock()
		delete(s.refreshingGroups, group)
		s.refreshMu.Unlock()
	}()
	printerList, err := s.store.CommandPrinters(group)
	if err != nil || len(printerList) == 0 {
		return
	}

	batchCommander, supportsBatch := s.commander.(printers.BatchStatusCommander)
	cloudSession, cloudAvailable := s.cloudSession()
	individual := make([]farmstorage.CommandPrinter, 0, len(printerList))
	cloudOnly := make([]printers.Printer, 0, len(printerList))
	for _, record := range printerList {
		printer := commandPrinterFromRecord(record)
		if supportsBatch && cloudAvailable && (strings.TrimSpace(printer.Host) == "" || strings.TrimSpace(printer.AccessCode) == "") {
			cloudOnly = append(cloudOnly, printer)
			continue
		}
		individual = append(individual, record)
	}

	s.runIndividualDashboardRefresh(individual)
	if len(cloudOnly) > 0 {
		s.refreshCloudOnlyPrinters(context.Background(), batchCommander, cloudSession, cloudOnly, force)
	}
	s.refreshCloudTaskSnapshots(context.Background(), printerList)
}

func (s *Server) refreshCloudTaskSnapshots(ctx context.Context, printerList []farmstorage.CommandPrinter) {
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil || len(printerList) == 0 {
		return
	}
	expectedPrints := make(map[string]map[string]any, len(printerList))
	for _, printer := range printerList {
		latest, latestErr := s.store.PrinterForCommand(printer.Serial)
		if latestErr == nil {
			printer = latest
		}
		printData, _ := printer.LastStatusPayload["print"].(map[string]any)
		expectedPrints[strings.ToUpper(strings.TrimSpace(printer.Serial))] = cloneTaskInfo(printData)
	}
	contextKey := cloud.TaskContextKey(expectedPrints)
	tasks, _, fetchErr := s.cachedCloudTasks(ctx, credentials.UID, credentials.AccessToken, expectedPrints, contextKey)
	if fetchErr != nil && len(tasks) == 0 {
		return
	}
	fetchedAt := time.Now().UTC().Format(time.RFC3339)
	updates := make(map[string]map[string]any, len(printerList))
	for _, printer := range printerList {
		serial := strings.ToUpper(strings.TrimSpace(printer.Serial))
		task := map[string]any{"serial": serial, "active": false, "source": "bambu-cloud-current-print"}
		if current, exists := tasks[serial]; exists {
			task = cloneTaskInfo(current)
		}
		task["fetched_at"] = fetchedAt
		updates[serial] = task
	}
	_ = s.store.UpdatePrinterCloudTasks(updates)
}

func (s *Server) cachedCloudTasks(ctx context.Context, uid int64, accessToken string, expectedPrints map[string]map[string]any, contextKey string) (map[string]cloud.TaskInfo, bool, error) {
	now := time.Now()
	s.cloudTaskMu.Lock()
	entry := s.cloudTaskCache[uid]
	if entry.contextKey == contextKey && entry.expiresAt.After(now) {
		s.cloudTaskMu.Unlock()
		return cloneCloudTasks(entry.tasks), false, errorFromText(entry.errorText)
	}
	if s.cloudTaskInFlight[uid] {
		s.cloudTaskMu.Unlock()
		return cloneCloudTasks(entry.tasks), false, errorFromText(entry.errorText)
	}
	s.cloudTaskInFlight[uid] = true
	s.cloudTaskMu.Unlock()

	tasks, err := s.cloudClient.FetchCurrentPrints(ctx, accessToken, expectedPrints)
	s.cloudTaskMu.Lock()
	defer s.cloudTaskMu.Unlock()
	delete(s.cloudTaskInFlight, uid)
	if err != nil {
		entry.errorText = err.Error()
		entry.contextKey = contextKey
		entry.expiresAt = now.Add(30 * time.Second)
		s.cloudTaskCache[uid] = entry
		return cloneCloudTasks(entry.tasks), false, err
	}
	entry = cloudTaskCacheEntry{tasks: cloneCloudTasks(tasks), contextKey: contextKey, expiresAt: now.Add(s.cloudTaskCacheTTL())}
	s.cloudTaskCache[uid] = entry
	return cloneCloudTasks(tasks), true, nil
}

func cloneCloudTasks(source map[string]cloud.TaskInfo) map[string]cloud.TaskInfo {
	result := make(map[string]cloud.TaskInfo, len(source))
	for serial, task := range source {
		result[serial] = cloud.TaskInfo(cloneTaskInfo(task))
	}
	return result
}

func cloneTaskInfo(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func errorFromText(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return fmt.Errorf("%s", value)
}

func (s *Server) runIndividualDashboardRefresh(printerList []farmstorage.CommandPrinter) {
	if len(printerList) == 0 {
		return
	}
	workerCount := s.cfg.PageRefreshWorkers
	if workerCount <= 0 {
		workerCount = 4
	}
	if workerCount > len(printerList) {
		workerCount = len(printerList)
	}
	jobs := make(chan farmstorage.CommandPrinter)
	var workers sync.WaitGroup
	for index := 0; index < workerCount; index++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for record := range jobs {
				s.refreshPrinterStatusForDashboard(context.Background(), commandPrinterFromRecord(record))
			}
		}()
	}
	for _, printer := range printerList {
		jobs <- printer
	}
	close(jobs)
	workers.Wait()
}

func (s *Server) refreshCloudOnlyPrinters(ctx context.Context, commander printers.BatchStatusCommander, session printers.MQTTSession, printerList []printers.Printer, force bool) {
	due := make([]printers.Printer, 0, len(printerList))
	for _, printer := range printerList {
		if s.claimCloudStatus(printer.Serial, force) {
			due = append(due, printer)
		}
	}
	if len(due) == 0 {
		return
	}
	serials := make([]string, 0, len(printerList))
	for _, printer := range due {
		serials = append(serials, printer.Serial)
	}
	batchStarted := time.Now()
	results := commander.FetchStatuses(ctx, session, serials)
	for _, printer := range due {
		result, exists := results[strings.ToUpper(strings.TrimSpace(printer.Serial))]
		if !exists {
			result = printers.Result{Serial: printer.Serial, Source: "cloud", Error: "云 MQTT 批量刷新未返回结果"}
		}
		s.recordPrinterDebug(printer.Serial, "mqtt.status.cloud.batch", errorFromResult(result), time.Since(batchStarted), "dashboard refresh")
		if result.OK && result.Payload != nil {
			_ = s.store.UpdatePrinterStatus(printer.Serial, result.Payload, valueOrFallback(result.Host, printer.Host), "page-cloud-batch", nil)
			continue
		}
		_ = s.store.MarkPrinterOffline(printer.Serial, valueOrFallback(result.Error, "云 MQTT 未返回有效状态"), "page-cloud-batch-offline", result.Host == "")
	}
}

func (s *Server) claimCloudStatus(serial string, force bool) bool {
	cooldown := s.cfg.CloudMQTTStatusCooldown
	if cooldown <= 0 {
		return true
	}
	key := strings.ToUpper(strings.TrimSpace(serial))
	now := time.Now()
	s.cloudStatusMu.Lock()
	defer s.cloudStatusMu.Unlock()
	if !force {
		if next, ok := s.cloudStatusNext[key]; ok && now.Before(next) {
			return false
		}
	}
	s.cloudStatusNext[key] = now.Add(cooldown)
	return true
}

func (s *Server) cloudTaskCacheTTL() time.Duration {
	if s.cfg.CloudTaskCacheTTL > 0 {
		return s.cfg.CloudTaskCacheTTL
	}
	return 30 * time.Second
}

func commandPrinterFromRecord(record farmstorage.CommandPrinter) printers.Printer {
	return printers.Printer{
		Serial: record.Serial, Name: record.Name, Model: record.Model, Host: record.Host, AccessCode: record.AccessCode,
		Online: record.Online, LocalMQTTEnabled: record.LocalMQTTEnabled, NozzleDiameter: record.NozzleDiameter,
		NozzleType: record.NozzleType, BedType: record.BedType, PrintStatus: record.PrintStatus, LastStatusPayload: record.LastStatusPayload,
	}
}

func (s *Server) dashboardRefreshActive(group string) bool {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	_, exists := s.refreshingGroups[group]
	return exists
}
