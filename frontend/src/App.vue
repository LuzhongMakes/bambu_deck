<script setup lang="ts">
import PrinterLabels from "./components/PrinterLabels.vue";
import DispatchQueue from "./components/DispatchQueue.vue";
import { schedule, type QueueResponse } from "./dispatchQueue";
import { historyGroups, interruptDispatch, newDispatch, paceChoices, streamDispatch, updateDispatch, type DispatchTarget } from "./batchDispatch";
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  Aim,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  CircleCheckFilled,
  CircleCloseFilled,
  Clock,
  CloseBold,
  Collection,
  Connection,
  CopyDocument,
  Delete,
  Download,
  Edit,
  FolderOpened,
  FolderRemove,
  HotWater,
  Key,
  Loading,
  MagicStick,
  Monitor,
  Moon,
  Operation,
  Plus,
  Refresh,
  RefreshRight,
  Search,
  Setting,
  Sunny,
  SwitchButton,
  Upload,
  VideoCamera,
  VideoPause,
  VideoPlay,
  WarnTriangleFilled
} from "@element-plus/icons-vue";
import { ElMessage, ElMessageBox, type UploadFile, type UploadUserFile } from "element-plus";
import brandLogo from "./assets/bambu-deck-logo.png";
import InterpolatedMjpeg from "./components/InterpolatedMjpeg.vue";
import McpAccess from "./components/McpAccess.vue";
import WebhookSettings from "./components/WebhookSettings.vue";
import LibraryScene from './components/LibraryScene.vue';
import ToolpathScene from './components/ToolpathScene.vue';
import SlicerPlatePreview from "./components/SlicerPlatePreview.vue";

type DashboardGroup = {
  name: string;
  count: number;
};

type Tray = {
  id?: string;
  raw_id?: string;
  active?: boolean;
  installed?: boolean;
  known_material?: boolean;
  type?: string;
  status?: string;
  status_class?: string;
  label?: string;
  name?: string;
  sub_brand?: string;
  detail?: string;
  color?: string;
  color_text?: string;
  color_label?: string;
  temp_min?: string;
  temp_max?: string;
};

type AmsUnit = {
  id?: string;
  temp?: string;
  humidity?: string;
  trays?: Tray[];
};

type HmsItem = {
  hms_code?: string;
  message?: { title?: string; description?: string; suggestion?: string; known?: boolean; source?: string } | string;
  wiki_url?: string;
  time_label?: string;
  code?: string;
  attr?: string;
  action?: string;
};

type PageWidth = "full" | "small" | "medium" | "large";
type PageCardColumns = 2 | 3 | 4 | 5 | 6;

type DashboardPrinter = {
  serial: string;
  name?: string;
  model?: string;
  host?: string;
  online?: boolean;
  print_status?: string;
  bed_type?: string;
  machine_group?: string;
  has_access_code?: boolean;
  local_mqtt_enabled?: boolean;
  snapshot_enabled?: boolean;
  storage_enabled?: boolean;
  print_block_reason?: string;
  connection?: { source?: string; label?: string; class?: string };
  offline?: { error?: string; source?: string; updated_at?: string };
  job?: {
    name?: string;
    raw_name?: string;
    file?: string;
    type?: string;
    active?: boolean;
    mapped_from_model_library?: boolean;
    model_library?: {
      model_id?: number;
      version_id?: number;
      model_name?: string;
      version_filename?: string;
      print_file?: string;
      bed_type?: string;
      plate_gcode?: string;
      print_time?: PrintTime;
      filament_usage?: FilamentUsage;
    };
    status?: { state?: string; label?: string; class?: string };
    progress?: number;
    remaining_minutes?: number;
    current_layer?: number;
    total_layers?: number;
    thumbnail_url?: string;
    started_at?: string;
    started_at_source?: string;
    cloud_task?: {
      task_id?: string;
      project_id?: string;
      profile_id?: string;
      plate_index?: number;
      bed_type?: string;
      print_time?: PrintTime;
      filament_usage?: FilamentUsage;
      filaments?: Array<{ type?: string; color?: string; used_g?: number; used_m?: number }>;
    };
  };
  temperature?: {
    nozzle?: number | null;
    nozzle_target?: number | null;
    bed?: number | null;
    bed_target?: number | null;
  };
  nozzle?: { type?: string; type_label?: string; diameter?: number | null };
  speed?: { level?: number; label?: string; percent?: number };
  light?: { on?: boolean; mode?: string };
  fans?: Array<{ key?: string; label?: string; percent?: number; raw?: number | null; known?: boolean }>;
  hms?: {
    active?: boolean;
    label?: string;
    count?: number;
    print_error?: number;
    msg?: number;
    items?: HmsItem[];
  };
  ams_units?: AmsUnit[];
  external_spool?: Tray | null;
  storage_cache?: StorageCache;
  sd_storage_cache?: StorageCache;
  storage_context?: {
    ams_options?: StoragePanelState["ams_options"];
    cache_version?: string;
    sd_cache_version?: string;
  };
};

type ModelPrintJobItem = {
  serial?: string;
  printer_name?: string;
  status?: string;
  error?: string;
};

type ModelPrintJob = {
  id?: number;
  status?: string;
  total_count?: number;
  success_count?: number;
  failed_count?: number;
  created_at?: string;
  completed_at?: string;
  items?: ModelPrintJobItem[];
};

type FilamentUsage = {
  length_mm?: number;
  length_m?: number;
  volume_cm3?: number;
  weight_g?: number;
  length_label?: string;
  volume_label?: string;
  weight_label?: string;
  summary_label?: string;
  known?: boolean;
};

type PrintTime = {
  model_seconds?: number;
  total_seconds?: number;
  model_label?: string;
  total_label?: string;
  known?: boolean;
};

type PrintFilament = {
  index?: number;
  type?: string;
  name?: string;
  preset?: string;
  brand?: string;
  color?: string;
};

type LibraryPlate = ModelVersion & {
  index:number; name:string; thumbnail:string; printable:boolean; has_mesh:boolean; reason:string; object_count:number;
  parameters:Record<string,string>;
};
type ModelVersion = {
  id?: number;
  model_id?: number;
  version_no?: number;
  original_filename?: string;
  display_name?: string;
  notes?: string;
  file_size?: number;
  created_at?: string;
  bed_type?: string;
  plate_gcode?: string;
  nozzle?: { diameter?: number; type_label?: string; type?: string; known?: boolean };
  filaments?: PrintFilament[];
  printer_model?: { label?: string; model?: string };
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
  history?: {
    job_count?: number;
    success_count?: number;
    failed_count?: number;
    jobs?: ModelPrintJob[];
  };
};

type ModelItem = {
  id: number;
  name: string;
  group_name?: string;
  tags?: string[];
  collection_id?: number | null;
  created_at?: string;
  updated_at?: string;
  latest_version?: ModelVersion;
  version_count?: number;
  total_print_jobs?: number;
  total_success_count?: number;
  total_failed_count?: number;
};

type ModelCollection = {
  id: number;
  name: string;
  description?: string;
  model_count?: number;
  preview_models?: ModelItem[];
  created_at?: string;
  updated_at?: string;
};

type FilterOption = {
  name: string;
  count: number;
};

type CloudPrinter = {
  serial: string;
  name?: string;
  cloud_name?: string;
  model?: string;
  online?: boolean;
  imported?: boolean;
};

type CloudSessionPublic = {
  uid?: string | number;
  username?: string;
  display_name?: string;
  label?: string;
  has_access_token?: boolean;
  saved_at?: string;
};

type CloudAccount = {
  uid?: string | number;
  username?: string;
  display_name?: string;
  label?: string;
  saved_at?: string;
  active?: boolean;
  printer_count?: number;
  has_access_token?: boolean;
};

type ApiErrorPayload = {
  ok?: boolean;
  error?: string;
  detail?: string | Array<{ msg?: string; detail?: string }>;
};

type CloudPrintersResponse = ApiErrorPayload & {
  printers?: CloudPrinter[];
  refreshed_at?: string;
  last_error?: string;
};

type CloudAccountsResponse = ApiErrorPayload & {
  session?: CloudSessionPublic | null;
  accounts?: CloudAccount[];
  cloud_accounts?: CloudAccount[];
  cloud_printer_cache?: { printers?: CloudPrinter[]; refreshed_at?: string; last_error?: string };
};

type CloudTaskItem = {
  task_id?: string;
  profile_id?: string;
  model_id?: string;
  design_id?: string;
  makerworld_model_id?: string;
  makerworld_url?: string;
  instance_id?: string;
  serial?: string;
  name?: string;
  status?: string;
  thumbnail_url?: string;
  plate_index?: number;
  start_time?: string;
  end_time?: string;
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
  bed_type?: string;
  reprintable?: boolean;
  use_ams?: boolean;
  ams_mapping?: number[];
  filaments?: Array<{ type?: string; color?: string; used_g?: number; used_m?: number }>;
  materials?: CloudTaskMaterial[];
  makerworld_export_available?: boolean;
  makerworld_export_label?: string;
};

type CloudTaskMaterial = {
  index?: number;
  type?: string;
  color?: string;
  used_g?: number;
  channel?: number;
  filament_id?: string;
};

type CloudFilamentValidation = {
  status?: "passed" | "blocked" | "unavailable";
  checked?: boolean;
  passed?: boolean;
  blocking?: boolean;
  summary?: string;
  materials?: CloudTaskMaterial[];
  checks?: Array<{ channel?: number | string; channel_label?: string; required?: string; actual?: string; matched?: boolean }>;
};

type CloudTaskReprintPreview = {
  target_serial_hint?: string;
  task_name?: string;
  plate_index?: number;
  bed_type?: string;
  use_ams?: boolean;
  ams_mapping?: number[];
  materials?: CloudTaskMaterial[];
  filament_validation?: CloudFilamentValidation;
  ams_options?: AmsOption[];
  external_option?: AmsOption | null;
  target_status?: CloudReprintTargetStatus;
  endpoint?: string;
};

type CloudReprintTargetStatus = {
  ok?: boolean;
  printable?: boolean;
  reason?: string;
  source?: string;
  print_status?: string;
  job_active?: boolean;
  status?: { state?: string; label?: string };
};

type CloudTaskReprintOptions = {
  use_ams: boolean;
  ams_mapping: number[];
  bed_leveling: boolean;
  timelapse: boolean;
};

type CloudFirmware = {
  serial?: string;
  current_version?: string;
  releases?: Array<{ version?: string; force_update?: boolean; description?: string }>;
  ams?: Array<{ unit_id?: string; software_version?: string; hardware_version?: string; tray_count?: number }>;
};

type CloudCameraCredentialSummary = {
  available?: boolean;
  type?: string;
  region?: string;
  ttcode_hint?: string;
  has_authkey?: boolean;
  has_password?: boolean;
  has_stream_key?: boolean;
  has_stream_salt?: boolean;
  stream_count?: number;
  peer_count?: number;
};

type CloudCameraStreamStage = {
  key?: string;
  label?: string;
  ok?: boolean;
};

type CloudCameraWorkerSummary = {
  state?: string;
  running?: boolean;
  has_frame?: boolean;
  viewer_count?: number;
  last_frame_at?: number;
  error?: string;
};

type CloudCameraStreamSummary = {
  playable?: boolean;
  bridge_configured?: boolean;
  bridge_name?: string;
  bridge_source?: string;
  library_source?: string;
  reason?: string;
  url?: string;
  frame_url?: string;
  worker?: CloudCameraWorkerSummary | null;
  stages?: CloudCameraStreamStage[];
};

type CloudPayload = Record<string, unknown>;

type ModelDetail = ModelItem & {
  versions?: ModelVersion[];
  total_print_jobs?: number;
  print_history?: {
    total_jobs?: number;
    success_count?: number;
    failed_count?: number;
  };
};

type ModelImportPreviewVersion = {
  version_no?: number;
  original_filename?: string;
  display_name?: string;
  asset_path?: string;
  file_sha1?: string;
  importable?: boolean;
  duplicate?: boolean;
  duplicate_reason?: string;
  warning?: string;
};

type ModelImportPreviewItem = {
  name?: string;
  group_name?: string;
  tags?: string[];
  thumbnail_data_url?: string;
  existing_model_id?: number | null;
  existing_model_name?: string;
  status?: string;
  status_label?: string;
  version_count?: number;
  importable_version_count?: number;
  duplicate_version_count?: number;
  warning_count?: number;
  warnings?: string[];
  versions?: ModelImportPreviewVersion[];
};

type ModelImportPreview = {
  summary?: {
    model_count?: number;
    version_count?: number;
    importable_version_count?: number;
    duplicate_version_count?: number;
    warning_count?: number;
  };
  models?: ModelImportPreviewItem[];
};

type BatchPrinterItem = {
  printer?: DashboardPrinter;
  eligible?: boolean;
  reasons?: string[];
  warnings?: string[];
  job_status?: { state?: string; label?: string };
  ams_options?: AmsOption[];
  requirements?: { filaments?: PrintFilament[]; bed_type?: string };
  snapshot_enabled?: boolean;
};

type BatchPrintPayload = {
  grouped_dispatch?: boolean;
  background_dispatch?: boolean;
  max_start_interval_seconds?: number;
  model?: ModelDetail;
  version?: ModelVersion;
  printers?: BatchPrinterItem[];
  transport?: "local" | "cloud";
};

type CloudPrintPlate = {
  index?: number;
  gcode_file?: string;
  bed_type?: string;
  filament_indices?: Array<number | string>;
  filament_types?: string[];
  filament_colors?: string[];
  nozzle_diameter?: number;
  thumbnail_data_url?: string;
  printer_model?: { raw?: string; model?: string; name?: string; label?: string; known?: boolean; source?: string };
};

type CloudPrintUploadDetails = {
  name?: string;
  size?: number;
  recommended_plate?: number;
  recommended_bed_type?: string;
  printer_model?: CloudPrintPlate["printer_model"];
  plates?: CloudPrintPlate[];
};

type CloudPrintCapability = {
  available?: boolean;
  reason?: string;
  platform?: string;
};

type BatchPrintOptions = {
  bed_leveling: boolean;
  flow_cali: boolean;
  vibration_cali: boolean;
  timelapse: boolean;
};

type StorageFile = {
  path?: string;
  name?: string;
  kind?: string;
  modified?: string;
  size_label?: string;
  thumbnail_url?: string;
  printable?: boolean;
  suspicious_name?: boolean;
  bed_type?: string;
  plate_gcode?: string;
  nozzle?: { label?: string; diameter?: number; known?: boolean };
  filaments?: PrintFilament[];
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
};

type StoragePanelState = {
  source: "cache" | "sd";
  files: StorageFile[];
  loading: boolean;
  last_read_at: string;
  last_error: string;
  next_offset: number;
  has_more: boolean;
  ams_options: AmsOption[];
};

type AmsOption = {
  raw_id?: string;
  label?: string;
  type?: string;
  name?: string;
  color?: string;
  color_text?: string;
  color_label?: string;
  source?: string;
  external?: boolean;
};

type StorageCache = {
  files?: StorageFile[];
  last_read_at?: string;
  last_error?: string;
  source?: "cache" | "sd";
};

type EventItem = {
  id?: number;
  serial?: string;
  kind?: string;
  message?: string;
  created_at?: string;
};

type CameraStatus = {
  serial?: string;
  host?: string;
  running?: boolean;
  last_error?: string;
  last_frame_at?: number;
  has_frame?: boolean;
};

type SlicerDraft = {
  id: number;
  name?: string;
  status?: string;
  manifest_path?: string;
  thumbnail_path?: string;
  plate_count?: number;
  object_count?: number;
  printer_preset?: string;
  process_preset?: string;
  layer_height?: string;
  thumbnail_url?: string;
  last_job_id?: number | null;
  created_at?: string;
  updated_at?: string;
};

type SlicerJob = {
  id: number;
  draft_id?: number;
  target_plate_id?: string;
  status?: string;
  progress?: number;
  output_path?: string;
  error_message?: string;
  created_at?: string;
  finished_at?: string;
};

type SlicerPresetItem = {
  name?: string;
  path?: string;
  scope?: string;
  preset_group?: "user" | "bambu" | "generic" | string;
  kind?: string;
  inherits?: string;
  inherits_chain?: string[];
  selectable?: boolean;
  printer_model?: string;
  printer_variant?: string;
  nozzle_diameters?: string[];
  default_print_profile?: string;
  compatible_printers?: string[];
  compatible_printers_condition?: string;
  compatible_prints?: string[];
  compatible_prints_condition?: string;
  layer_height?: string;
  filament_type?: string;
  build_volume?: {
    width?: number;
    depth?: number;
    height?: number;
    origin?: number[];
    center?: number[];
    printable_area?: Array<number[] | string>;
    bed_exclude_area?: Array<number[] | string>;
  };
};

type SlicerPresetCompatibility = "compatible" | "incompatible" | "unknown";

type SlicerInstanceBounds = {
  width: number;
  depth: number;
  height: number;
  minX: number;
  maxX: number;
  minY: number;
  maxY: number;
  minZ: number;
  maxZ: number;
};

type SlicerLayoutIssue = {
  kind: "bounds" | "height" | "overlap";
  message: string;
  instanceId?: string;
};

type AiDetectionState = {
  serial?: string;
  job_signature?: string;
  last_checked_at?: string;
  last_status?: string;
  last_confidence?: number;
  last_description?: string;
  last_reason?: string;
  last_alerted_at?: string;
  last_error?: string;
  frame_source?: string;
  updated_at?: string;
};

type AiDetectionLog = {
  id: number;
  serial: string;
  printer_name?: string;
  job?: string;
  job_signature?: string;
  checked_at?: string;
  status?: string;
  confidence?: number;
  description?: string;
  reason?: string;
  raw?: string;
  frame_source?: string;
  ok?: boolean;
  error?: string;
  alerted?: boolean;
  attempts?: number;
  created_at?: string;
  frame_image_url?: string;
  reference_image_url?: string;
  frame_captured_at?: string;
  frame_image_available?: boolean;
  reference_image_source?: string;
  reference_image_skipped_reason?: string;
  stored_image_bytes?: number;
};

type AiDetectionSettings = {
  enabled: boolean;
  vision_provider: "xiaomi" | "qwen";
  qwen_model: string;
  has_qwen_api_key: boolean;
  xiaomi_model: string;
  has_xiaomi_api_key: boolean;
  xiaomi_api_key_masked: string;
  has_feishu_webhook: boolean;
  feishu_webhook_masked: string;
  check_interval_seconds: number;
  confidence_threshold: number;
  notify_suspect: boolean;
  alert_cooldown_seconds: number;
  image_storage_max_bytes: number;
  stored_image_bytes?: number;
  updated_at?: string;
};


type ActiveView = "overview" | "dashboard" | "models" | "slicer" | "account";

const host = document.querySelector<HTMLElement>("#element-app");
const sessionLabel = host?.dataset.sessionLabel || "未登录拓竹账号";
const initialHasSession = sessionLabel.startsWith("已登录");

function normalizeView(value: string): ActiveView {
  const key = value.replace(/^#\/?/, "").trim().toLowerCase();
  if (key === "overview") return "overview";
  if (key === "models") return "models";
  if (key === "slicer") return "slicer";
  if (key === "account" || key === "login") return "account";
  return "dashboard";
}

function initialActiveView(): ActiveView {
  return normalizeView(window.location.hash || "dashboard");
}

const activeView = ref<ActiveView>(initialActiveView());
const shellNav = ref<HTMLElement | null>(null);
const shellNavOverflow = ref(false);
const shellNavCanLeft = ref(false);
const shellNavCanRight = ref(false);
let shellNavResizeObserver: ResizeObserver | null = null;
const printers = ref<DashboardPrinter[]>([]);
const dashboardGroups = ref<DashboardGroup[]>([]);
const selectedDashboardGroup = ref("__all__");
const dashboardQuery = ref("");
const dashboardStatus = ref("all");
const focusedDashboardSerial = ref("");
const models = ref<ModelItem[]>([]);
const modelCollections = ref<ModelCollection[]>([]);
const activeCollectionId = ref<number | null>(null);
const groups = ref<FilterOption[]>([]);
const tags = ref<FilterOption[]>([]);
const modelQuery = ref("");
const selectedGroups = ref<string[]>([]);
const selectedTags = ref<string[]>([]);
const modelSort = ref("updated_desc");
const modelExportMode = ref(false);

const selectedModelIds = ref<Record<number, boolean>>({});
const modelImportInput = ref<HTMLInputElement | null>(null);
const modelImportFile = ref<File | null>(null);
const modelImportPreview = ref<ModelImportPreview | null>(null);
const modelImportPreviewDialogVisible = ref(false);
const modelImportPreviewLoading = ref(false);
const modelPage = ref(1);
const modelPageSize = ref(12);
const slicerDrafts = ref<SlicerDraft[]>([]);
const slicerJobs = ref<SlicerJob[]>([]);
const slicerUploadInput = ref<HTMLInputElement | null>(null);
const slicerAppendUploadInput = ref<HTMLInputElement | null>(null);
const slicerLoading = ref(false);
const slicerUploading = ref(false);
const slicerAppendingSource = ref(false);
const slicerDetecting = ref(false);
const slicerRecentJobsCollapsed = ref(true);
const slicerRecentJobsVisibleCount = ref(3);
const slicerActiveJobId = ref<number | null>(null);
const slicerIncludeDeleted = ref(false);
const slicerSettingsDialogVisible = ref(false);
const slicerSettingsSaving = ref(false);
const slicerLogDialogVisible = ref(false);
const slicerLogTitle = ref("");
const slicerLogText = ref("");
const slicerLogLoading = ref(false);
const slicerHistoryDialogVisible = ref(false);
const slicerHistoryLoading = ref(false);
const slicerHistoryDraft = ref<SlicerDraft | null>(null);
const slicerHistoryJobs = ref<SlicerJob[]>([]);
const slicerResultDialogVisible = ref(false);
const slicerResultLoading = ref(false);
const slicerResultJob = ref<SlicerJob | null>(null);
const slicerResultDraft = ref<SlicerDraft | null>(null);
const slicerResultData = ref<Record<string, any>>({});
const slicerAutosaveDelayMs = ref(2000);
const slicerPresetLoading = ref(false);
const slicerParamTab = ref<"preset" | "quality" | "support" | "layout">("preset");
const slicerSupportTypes = ["normal(auto)", "tree(auto)", "normal(manual)", "tree(manual)"] as const;
const slicerPresets = ref<{ machines: SlicerPresetItem[]; processes: SlicerPresetItem[]; filaments: SlicerPresetItem[]; config_root?: string }>({
  machines: [],
  processes: [],
  filaments: []
});
const slicerSettingsForm = ref({
  bambu_studio_bin: "",
  auto_save_delay_ms: 2000,
  slice_timeout_seconds: 0
});
const activeSlicerDraft = ref<SlicerDraft | null>(null);
const activeSlicerManifest = ref<Record<string, any> | null>(null);
const selectedSlicerPlateId = ref("plate_1");
const selectedSlicerInstanceId = ref("");
const slicerInstanceBounds = ref<Record<string, SlicerInstanceBounds>>({});
const slicerPreviewRef = ref<{
  autoOrientPlate: () => { ready: boolean; oriented: number; skipped: number };
  captureThumbnail: () => string;
} | null>(null);
const slicerDraggedInstanceId = ref("");
const slicerDropTargetId = ref("");
const slicerInstanceContextMenu = ref<{ visible: boolean; x: number; y: number; instanceId: string }>({
  visible: false,
  x: 0,
  y: 0,
  instanceId: ""
});
const slicerEditorLoading = ref(false);
const slicerSaving = ref(false);
let slicerAutosaveTimer: number | null = null;
const loadingPrinters = ref(false);
const loadingModels = ref(false);
const exportingModels = ref(false);
const importingModels = ref(false);
const createDialogVisible = ref(false);
const collectionDialogVisible = ref(false);
const deleteCollectionDialogVisible = ref(false);
const collectionSaving = ref(false);
const deletingCollection = ref(false);
const editingCollection = ref<ModelCollection | null>(null);
const collectionForm = ref({ name: "", description: "" });
const deleteCollectionMode = ref<"keep" | "cascade">("keep");
const moveToCollectionDialogVisible = ref(false);
const moveToCollectionModel = ref<ModelItem | null>(null);
const moveToCollectionId = ref<number | null>(null);
const movingModelToCollection = ref(false);
const draggedModelId = ref<number | null>(null);
const collectionDropTargetId = ref<number | null>(null);
const modelContextMenu = ref<{ visible: boolean; x: number; y: number; model: ModelItem | null }>({
  visible: false,
  x: 0,
  y: 0,
  model: null
});
const removingModelFromCollectionId = ref<number | null>(null);
const detailDrawerVisible = ref(false);
const uploadDialogVisible = ref(false);
const savingModel = ref(false);
const loadingDetail = ref(false);
const uploadingVersion = ref(false);
const temperatureDialogVisible = ref(false);
const videoDialogVisible = ref(false);
const axisDialogVisible = ref(false);
const activeModel = ref<ModelDetail | null>(null);
const activePrinter = ref<DashboardPrinter | null>(null);
const axisPrinter = ref<DashboardPrinter | null>(null);
const axisCommandLoading = ref("");
const revealedSerials = ref<Record<string, boolean>>({});
const createForm = ref({ name: "", group_name: "", tags: [] as string[], collection_id: null as number | null });
const editForm = ref({ name: "", group_name: "", tags: [] as string[], collection_id: null as number | null });
const versionInfoDrafts = ref<Record<number, { display_name: string; notes: string }>>({});
const editingVersionInfo = ref<Record<number, boolean>>({});
const savingVersionInfo = ref<Record<number, boolean>>({});
const temperatureForm = ref({ nozzle_temp: "", bed_temp: "" });
const temperatureOriginal = ref({ nozzle_temp: "", bed_temp: "" });
const fanEditorVisibleKey = ref("");
const fanEditorPercent = ref(0);
const fanEditorTarget = ref<{ serial: string; fanKey: string } | null>(null);
const colorMappingDialogVisible = ref(false);
const colorMappingSaving = ref(false);
const colorMappingForm = ref({ rgb_code: "", label: "" });
const hmsMappingDialogVisible = ref(false);
const hmsMappingSaving = ref(false);
const hmsMappingForm = ref({ hms_code: "", title: "", description: "", suggestion: "" });
const uploadFiles = ref<UploadUserFile[]>([]);
const actionLoading = ref<Record<string, boolean>>({});
const snapshotUrls = ref<Record<string, string>>({});
const cloudSnapshotUrls = ref<Record<string, string>>({});
const cloudSnapshotStates = ref<Record<string, "idle" | "connecting" | "reconnecting" | "playing" | "failed">>({});
const cloudCameraAutoRefreshEnabled = ref(false);
const videoOpenedAt = ref(0);
const frameInterpolationEnabled = ref(false);
const snapshotRequestSeq: Record<string, number> = {};
const cloudSnapshotRequestSeq: Record<string, number> = {};
const cloudSnapshotQueue: string[] = [];
const cloudSnapshotQueued = new Set<string>();
const cloudSnapshotInFlight = new Set<string>();
const cloudSnapshotControllers = new Map<string, AbortController>();
const cloudSnapshotFailureStartedAt: Record<string, number> = {};
const visibleDashboardSerials = new Set<string>();
const visibleOverviewCameraSerials = new Set<string>();
const overviewCameraVisibilityVersion = ref(0);
const OVERVIEW_CAMERA_MAX_ACTIVE = 5;
let cloudSnapshotActiveRequests = 0;
let cloudSnapshotGeneration = 0;
let cloudCameraProbeRequestSeq = 0;
let cloudCameraObserver: IntersectionObserver | undefined;
const loginStep = ref<"account" | "code">("account");
const loginForm = ref({ account: "", code: "" });
const loginFormVisible = ref(!initialHasSession);
const sessionInfo = ref<CloudSessionPublic | null>(
  initialHasSession ? { username: sessionLabel.replace(/^已登录：/, ""), label: sessionLabel.replace(/^已登录：/, ""), has_access_token: true } : null
);
const loginStatus = ref("");
const loginStatusType = ref<"success" | "warning" | "error" | "info">("info");
const cloudAccounts = ref<CloudAccount[]>([]);
const switchingCloudUid = ref<string | number | null>(null);
const aliasEditingUid = ref<string | number | null>(null);
const aliasDraft = ref("");
const aliasSaving = ref(false);
const cloudPrinters = ref<CloudPrinter[]>([]);
const selectedCloudSerials = ref<string[]>([]);
const cloudSelectionTouched = ref(false);
const cloudQuery = ref("");
const cloudStatus = ref("all");
const cloudCache = ref({ refreshed_at: "", last_error: "" });
const accountLoading = ref(false);
const printerDebugEnabled = ref(false);
const printerDebugSaving = ref(false);
const printerDebugSerial = ref("");
const printerDebugLogs = ref<Record<string, unknown>[]>([]);
const printerDebugLoading = ref(false);
const cloudDetailVisible = ref(false);
const cloudDetailLoading = ref(false);
const cloudRenameSaving = ref(false);
const cloudDetailError = ref("");
const cloudDetailPrinter = ref<CloudPrinter | null>(null);
const cloudDetailFirmware = ref<CloudFirmware | null>(null);
const cloudDetailTasks = ref<CloudTaskItem[]>([]);
const cloudDetailTaskTotal = ref(0);
const cloudCapabilityLoading = ref(false);
const cloudCapabilityLoaded = ref(false);
const cloudCapabilityError = ref("");
const cloudDeviceInfo = ref<CloudPayload | null>(null);
const cloudCameraCredentials = ref<CloudCameraCredentialSummary | null>(null);
const cloudNotifications = ref<CloudPayload | null>(null);
const cloudSlicerSettings = ref<CloudPayload | null>(null);
const cloudSlicerResources = ref<CloudPayload | null>(null);
const cloudRename = ref("");
const cloudHistoryDialogVisible = ref(false);
const cloudHistoryLoading = ref(false);
const cloudHistoryError = ref("");
const cloudHistoryPrinter = ref<DashboardPrinter | null>(null);
const cloudHistoryTasks = ref<CloudTaskItem[]>([]);
const cloudHistoryTaskTotal = ref(0);
const cloudHistoryPage = ref(1);
const cloudHistoryPageSize = 20;
const cloudHistoryPageCount = computed(() => Math.max(1, Math.ceil(cloudHistoryTaskTotal.value / cloudHistoryPageSize)));
const cloudHistoryReprintLoading = ref<Record<string, boolean>>({});
const cloudHistoryReprintSubmitted = ref<Record<string, boolean>>({});
const cloudHistoryMWExporting = ref<Record<string, boolean>>({});
const cloudHistoryStatusChecked = ref(false);
const cloudHistoryStatusError = ref("");
const cloudCameraProbeVisible = ref(false);
const cloudCameraProbeLoading = ref(false);
const cloudCameraProbePrinter = ref<DashboardPrinter | CloudPrinter | null>(null);
const cloudCameraProbeResult = ref<CloudCameraCredentialSummary | null>(null);
const cloudCameraProbeStream = ref<CloudCameraStreamSummary | null>(null);
const cloudCameraProbeStreamUrl = ref("");
const cloudCameraProbeStreamError = ref("");
const cloudCameraProbeError = ref("");
const cloudReprintDialogVisible = ref(false);
const cloudReprintTask = ref<CloudTaskItem | null>(null);
const cloudReprintPreview = ref<CloudTaskReprintPreview | null>(null);
const cloudReprintUseAMS = ref(false);
const cloudReprintMapping = ref<string[]>([]);
const cloudReprintBedLeveling = ref(false);
const cloudReprintTimelapse = ref(false);
const cloudReprintSubmitting = ref(false);
const batchDialogVisible = ref(false);
const batchLoading = ref(false);
const batchSubmitting = ref(false);
const batchData = ref<BatchPrintPayload | null>(null);
const plateLists=ref<Record<number,LibraryPlate[]>>({});
const plateChoice=ref<Record<number,number>>({});
const plateErrors=ref<Record<number,string>>({});
const plateLoading=new Set<number>();
const plateVersion=ref<ModelVersion>();
const plateDialog=ref(false);
const plateMode=ref('盘面预览');
const batchPlate=ref(0);
const plateList=computed(()=>plateLists.value[Number(plateVersion.value?.id)]||[]);
const selectedPlate=computed(()=>currentPlate(plateVersion.value));
const activeBatchVersionId = ref<number | null>(null);
const batchTransport = ref<"local" | "cloud">("local");
const batchPrintOptions = ref<BatchPrintOptions>({ bed_leveling: false, flow_cali: false, vibration_cali: false, timelapse: false });
const batchProgressDialogVisible = ref(false);
const batchProgressRunning = ref(false);
const batchRun = ref(newDispatch());
const pendingBatchPrinters = ref<DispatchTarget[]>([]);
const batchPaced = ref(true);
const batchSeconds = ref("60");
const batchGrouped = ref(false);
const batchBackground = ref(false);
const labelsVisible = ref(false);
const queueVisible = ref(false);
const queueFocus = ref(0);
const batchPlan = computed(() => schedule(pendingBatchPrinters.value, batchPaced.value, batchSeconds.value,
  batchData.value?.max_start_interval_seconds, batchGrouped.value, batchBackground.value));
const reviewSteps = computed(() => batchReview.value ? newDispatch(batchPlan.value.ordered).steps : batchRun.value.steps);
function openQueue(id = 0) {
  queueFocus.value = id;
  queueVisible.value = true;
}
function loadQueue() { return fetchJson<QueueResponse>("/api/model-print-jobs"); }
function cancelQueued(id: number) { return fetchJson(`/api/model-print-jobs/${id}/stop-pending`, { method: "POST" }); }

const batchReview = computed(() => !batchProgressRunning.value && !batchRun.value.finished);
const batchProgressTitle = ref("");
const batchRefreshSerialsAfterClose = ref<string[]>([]);
const batchPendingPrintSerials = ref<Record<string, boolean>>({});
const batchGroup = ref("");
const batchStatus = ref("all");
const batchQuery = ref("");
const batchChecked = ref<Record<string, boolean>>({});
const batchMappings = ref<Record<string, string[]>>({});
const cloudPrintDialogVisible = ref(false);
const cloudPrintPrinter = ref<DashboardPrinter | null>(null);
const cloudPrintCapability = ref<CloudPrintCapability | null>(null);
const cloudPrintCapabilityLoading = ref(false);
const cloudPrintUploading = ref(false);
const cloudPrintSubmitting = ref(false);
const cloudPrintUploadFiles = ref<UploadUserFile[]>([]);
const cloudPrintUploadToken = ref("");
const cloudPrintDetails = ref<CloudPrintUploadDetails | null>(null);
const cloudPrintPlateIndex = ref<number | null>(null);
const cloudPrintProjectName = ref("");
const cloudPrintBedType = ref("");
const cloudPrintUseAMS = ref(true);
const cloudPrintMappings = ref<string[]>([]);
const cloudPrintOptions = ref<BatchPrintOptions>({ bed_leveling: false, flow_cali: false, vibration_cali: false, timelapse: false });
const storagePanels = ref<Record<string, StoragePanelState>>({});
const storageCollapsed = ref<Record<string, boolean>>({});
const storageUploading = ref<Record<string, boolean>>({});
const storageExporting = ref<Record<string, boolean>>({});
const storageLoadInFlight = new Set<string>();
const storagePrintDialogVisible = ref(false);
const activeStoragePrinter = ref<DashboardPrinter | null>(null);
const activeStorageFile = ref<StorageFile | null>(null);
const storagePrintForm = ref({ plate: 1, bed_leveling: true, flow_cali: false, vibration_cali: false, timelapse: false, use_ams: true, print_transport: "auto" });
const storagePrintMappings = ref<string[]>([]);
const events = ref<EventItem[]>([]);
const eventsExpanded = ref(false);
const cameraStatuses = ref<CameraStatus[]>([]);
const loadingCameras = ref(false);
const manualForm = ref({ name: "", serial: "", model: "P1S", machine_group: "未分组", host: "", access_code: "" });
const manualSaving = ref(false);
const orderDialogVisible = ref(false);
const orderSerials = ref<string[]>([]);
const orderSaving = ref(false);
const draggingOrderSerial = ref("");
const groupDialogVisible = ref(false);
const groupSaving = ref(false);
const groupForm = ref({ machine_group: "" });
const bedTypeDialogVisible = ref(false);
const bedTypeSaving = ref(false);
const bedTypeForm = ref({ bed_type: "" });
const resultDrawerVisible = ref(false);
const lastResult = ref<{ title: string; ok: boolean; data: unknown; at: string } | null>(null);
const previewDialogVisible = ref(false);
const imagePreview = ref({ title: "", meta: "", src: "" });
const dashboardRefreshSeconds = ref(5);
const snapshotRefreshSeconds = ref(5);
const dashboardLoadedAt = ref("");
const dashboardSyncStatus = ref("后台同步待启动");
let dashboardRefreshTimer: number | undefined;
let snapshotRefreshTimer: number | undefined;
let modelFilterTimer: number | undefined;
let dashboardEnterRefreshTimer: number | undefined;
let dashboardLoadInFlight = false;
let lastDashboardEnterRefreshAt = 0;
let lastDashboardAutoSyncAt = 0;
let dashboardFollowupReloadTimers: number[] = [];
let dashboardTimerIntervalMs = 0;
let batchPostPrintRefreshTimer: number | undefined;

const REFRESH_SECONDS_KEY = "bambuDeck.ui.dashboardRefreshSeconds";
const SNAPSHOT_SECONDS_KEY = "bambuDeck.ui.snapshotRefreshSeconds";
const CAMERA_INTERPOLATION_KEY = "bambuDeck.ui.cameraFrameInterpolation.v1";
const CLOUD_CAMERA_AUTO_REFRESH_KEY = "bambuDeck.ui.cloudCameraAutoRefresh.v1";
const STORAGE_COLLAPSED_KEY = "bambuDeck.ui.storageCollapsed.v1";
const SLICER_RECENT_JOBS_COLLAPSED_KEY = "bambuDeck.slicer.recentJobsCollapsed.v1";
const SLICER_RECENT_JOBS_PAGE_SIZE = 3;
const BATCH_PRINT_OPTIONS_KEY = "bambuDeck.ui.batchPrintOptions.v1";
const DASHBOARD_GROUP_FILTER_KEY = "bambuDeck.ui.dashboardGroupFilter.v1";
const PAGE_WIDTH_KEY = "bambuDeck.ui.pageWidth.v1";
const LEGACY_DASHBOARD_WORKBENCH_WIDTH_KEY = "bambuDeck.ui.dashboardWorkbenchWidth.v1";
const PAGE_OVERVIEW_COLUMNS_KEY = "bambuDeck.ui.pageOverviewColumns.v1";
const PAGE_DASHBOARD_COLUMNS_KEY = "bambuDeck.ui.pageDashboardColumns.v1";
const DASHBOARD_GROUP_FILTER_TTL_MS = 24 * 60 * 60 * 1000;
const DASHBOARD_ENTER_REFRESH_DELAY_MS = 2200;
const DASHBOARD_ENTER_REFRESH_COOLDOWN_MS = 15000;
const DASHBOARD_AUTO_SYNC_MIN_INTERVAL_MS = 10000;
const DASHBOARD_LOCAL_RECOVERY_INTERVAL_MS = 3000;
const BED_TYPE_LABELS: Record<string, string> = {
  textured_plate: "纹理 PEI 板",
  textured_pei_plate: "纹理 PEI 板",
  supertack_plate: "冷打板",
  super_tack_plate: "冷打板",
  cool_plate: "冷板",
  cold_plate: "冷板",
  eng_plate: "工程板",
  engineering_plate: "工程板",
  hot_plate: "高温板",
  smooth_pei_plate: "光面 PEI 板"
};
const BED_TYPE_OPTIONS = [
  { value: "textured_plate", label: "纹理 PEI 板" },
  { value: "supertack_plate", label: "冷打板" },
  { value: "smooth_pei_plate", label: "光面 PEI 板" },
  { value: "cool_plate", label: "冷板" },
  { value: "eng_plate", label: "工程板" },
  { value: "hot_plate", label: "高温板" }
];
const MODEL_UPLOAD_ACCEPT = "";
const HARVEST_ACK_KEY = "bambuDeck.ui.harvestAck.v1";
const harvestAcknowledged = ref<Record<string, string>>({});
const pageWidth = ref<PageWidth>("large");
const pageOverviewColumns = ref<PageCardColumns>(4);
const pageDashboardColumns = ref<PageCardColumns>(4);
const pageWidthOptions = [
  { label: "满铺", value: "full" },
  { label: "小", value: "small" },
  { label: "中", value: "medium" },
  { label: "大", value: "large" }
];
const pageCardColumnOptions = [2, 3, 4, 5, 6].map((value) => ({ label: `${value} 列`, value }));
const overviewAiVisionEnabled = ref(false);
const overviewCardView = ref<"info" | "camera">("info");
const overviewCardCameraOverrides = ref<Record<string, boolean>>({});
const aiDetectionStates = ref<Record<string, AiDetectionState>>({});
const aiDetectionLogsDialogVisible = ref(false);
const aiDetectionLogsLoading = ref(false);
const aiDetectionLogsPrinter = ref<DashboardPrinter | null>(null);
const aiDetectionLogs = ref<AiDetectionLog[]>([]);
const aiDetectionDialogVisible = ref(false);
const aiDetectionLoading = ref(false);
const aiDetectionSaving = ref(false);
const aiDetectionTestingWebhook = ref(false);
const aiDetectionConfigured = ref<AiDetectionSettings | null>(null);
const aiDetectionForm = ref({
  enabled: false,
  vision_provider: "xiaomi", qwen_model: "qwen3-vl-flash", qwen_api_key: "", clear_qwen_api_key: false,
  xiaomi_model: "mimo-v2.5",
  xiaomi_api_key: "",
  feishu_webhook_url: "",
  check_interval_seconds: 120,
  confidence_threshold: 0.8,
  notify_suspect: false,
  alert_cooldown_seconds: 1800,
  image_storage_max_mb: 2048,
  clear_xiaomi_api_key: false,
  clear_feishu_webhook: false
});

const printerSummary = computed(() => {
  const total = printers.value.length;
  const online = printers.value.filter((printer) => printer.online).length;
  const printing = printers.value.filter((printer) => dashboardStatusKey(printer) === "printing").length;
  const harvest = printers.value.filter((printer) => printerHarvestPending(printer)).length;
  const offline = printers.value.filter((printer) => !printer.online).length;
  const error = printers.value.filter((printer) => printer.online && printerOverviewState(printer) === "error").length;
  return { total, online, printing, harvest, offline, error };
});

const dashboardGroupOptions = computed(() => {
  const total = dashboardGroups.value.reduce((sum, group) => sum + Number(group.count || 0), 0);
  return [
    { label: `全部 ${total}`, value: "__all__" },
    ...dashboardGroups.value.map((group) => ({ label: `${group.name} ${group.count}`, value: group.name }))
  ];
});

function dashboardSearchText(printer: DashboardPrinter) {
  return [
    printer.name,
    printer.serial,
    printer.model,
    printer.machine_group,
    printer.host,
    printer.print_status,
    printer.connection?.label,
    printer.job?.name,
    printer.job?.status?.label,
    printer.offline?.error
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}

function dashboardStatusKey(printer: DashboardPrinter) {
  if (!printer.online) return "offline";
  if (printerHarvestPending(printer)) return "harvest";
  if (printer.job?.active) return "printing";
  const text = String(printer.job?.status?.state || printer.print_status || "").toLowerCase();
  if (text.includes("print") || text.includes("run") || text.includes("打印")) return "printing";
  if (text.includes("pause") || text.includes("暂停")) return "paused";
  if (text.includes("idle") || text.includes("空闲") || text.includes("ready")) return "idle";
  if (printer.local_mqtt_enabled) return "local";
  return "online";
}

const filteredDashboardPrinters = computed(() => {
  const query = dashboardQuery.value.trim().toLowerCase();
  return printers.value.filter((printer) => {
    const status = dashboardStatusKey(printer);
    const statusOk =
      dashboardStatus.value === "all" ||
      dashboardStatus.value === status ||
      (dashboardStatus.value === "online" && printer.online) ||
      (dashboardStatus.value === "local" && printer.local_mqtt_enabled);
    const queryOk = !query || dashboardSearchText(printer).includes(query);
    return statusOk && queryOk;
  });
});

function dashboardStatusLabel(value: string) {
  const labels: Record<string, string> = {
    all: "全部状态",
    online: "在线",
    local: "本地 MQTT",
    printing: "打印中",
    paused: "暂停",
    harvest: "待收菜",
    idle: "空闲",
    offline: "未知/离线"
  };
  return labels[value] || value;
}

const dashboardFilterSummary = computed(() => {
  const parts = [];
  if (dashboardQuery.value.trim()) parts.push(`关键词 ${dashboardQuery.value.trim()}`);
  if (dashboardStatus.value !== "all") parts.push(`状态 ${dashboardStatusLabel(dashboardStatus.value)}`);
  return parts.length
    ? `已应用：${parts.join(" / ")} · 当前显示 ${filteredDashboardPrinters.value.length}/${printers.value.length} 台`
    : `当前分组显示 ${printers.value.length} 台`;
});

function clearDashboardFilters() {
  dashboardQuery.value = "";
  dashboardStatus.value = "all";
}

function readPageWidth(): PageWidth {
  const value = window.localStorage.getItem(PAGE_WIDTH_KEY) || window.localStorage.getItem(LEGACY_DASHBOARD_WORKBENCH_WIDTH_KEY);
  return pageWidthOptions.some((option) => option.value === value)
    ? value as PageWidth
    : "large";
}

function readPageCardColumns(key: string, fallback: PageCardColumns): PageCardColumns {
  const value = Number.parseInt(window.localStorage.getItem(key) || "", 10);
  return pageCardColumnOptions.some((option) => option.value === value) ? value as PageCardColumns : fallback;
}

function savePageCardColumns(key: string, value: PageCardColumns) {
  try {
    window.localStorage.setItem(key, String(value));
  } catch {
    // Ignore storage failures so layout controls remain usable in restricted browser modes.
  }
}

function savePageWidth(value: PageWidth) {
  try {
    window.localStorage.setItem(PAGE_WIDTH_KEY, value);
  } catch {
    // Ignore storage failures so layout controls remain usable in restricted browser modes.
  }
}

function pageWidthLabel(value: PageWidth = pageWidth.value) {
  return pageWidthOptions.find((option) => option.value === value)?.label || "大";
}

function setPageWidth(value: string | number | boolean) {
  if (typeof value !== "string" || !pageWidthOptions.some((option) => option.value === value)) return;
  pageWidth.value = value as PageWidth;
}

function readHarvestAcknowledged() {
  try {
    const raw = window.localStorage.getItem(HARVEST_ACK_KEY);
    const parsed = raw ? JSON.parse(raw) : {};
    return parsed && typeof parsed === "object" ? (parsed as Record<string, string>) : {};
  } catch {
    return {};
  }
}

function saveHarvestAcknowledged() {
  try {
    window.localStorage.setItem(HARVEST_ACK_KEY, JSON.stringify(harvestAcknowledged.value));
  } catch {
    // Browser storage can be unavailable in private mode.
  }
}

function printerHarvestSignature(printer: DashboardPrinter) {
  return [printer.serial, printer.job?.file, printer.job?.raw_name, printer.job?.name, printer.job?.started_at].filter(Boolean).join("|") || printer.serial;
}

function printerJobFinished(printer: DashboardPrinter) {
  if (!printer.online || printer.job?.active) return false;
  const text = [printer.job?.status?.state, printer.job?.status?.label, printer.print_status].filter(Boolean).join(" ").toLowerCase();
  const hasJobIdentity = Boolean(printer.job?.name || printer.job?.file || printer.job?.raw_name);
  const progress = Number(printer.job?.progress || 0);
  return hasJobIdentity && (progress >= 100 || /finish|finished|completed|success|完成|打印完成/.test(text));
}

function printerHarvestPending(printer: DashboardPrinter) {
  if (!printerJobFinished(printer)) return false;
  return harvestAcknowledged.value[printer.serial] !== printerHarvestSignature(printer);
}

function aiDetectionStateFor(printer: DashboardPrinter) {
  return aiDetectionStates.value[String(printer.serial || "").toUpperCase()] || null;
}

function aiDetectionStatusLabel(status?: string) {
  return ({ normal: "AI 正常", spaghetti: "AI 炒面", suspect_spaghetti: "AI 疑似", unknown: "AI 待检测" } as Record<string, string>)[status || "unknown"] || "AI 待检测";
}

function aiDetectionStatusType(status?: string) {
  if (status === "spaghetti") return "danger";
  if (status === "suspect_spaghetti") return "warning";
  if (status === "normal") return "success";
  return "info";
}

function overviewCameraIsActive(printer: DashboardPrinter) {
  void overviewCameraVisibilityVersion.value;
  if (activeView.value !== "overview" || !overviewCardCameraEnabled(printer) || !visibleOverviewCameraSerials.has(printer.serial)) return false;
  return filteredDashboardPrinters.value
    .filter((item) => overviewCardCameraEnabled(item) && visibleOverviewCameraSerials.has(item.serial))
    .slice(0, OVERVIEW_CAMERA_MAX_ACTIVE)
    .some((item) => item.serial === printer.serial);
}

function overviewCameraWaiting(printer: DashboardPrinter) {
  void overviewCameraVisibilityVersion.value;
  if (!overviewCardCameraEnabled(printer) || !visibleOverviewCameraSerials.has(printer.serial)) return false;
  return filteredDashboardPrinters.value
    .filter((item) => overviewCardCameraEnabled(item) && visibleOverviewCameraSerials.has(item.serial))
    .findIndex((item) => item.serial === printer.serial) >= OVERVIEW_CAMERA_MAX_ACTIVE;
}

function overviewCardCameraEnabled(printer: DashboardPrinter) {
  const override = overviewCardCameraOverrides.value[printer.serial];
  return override === undefined ? overviewCardView.value === "camera" : override;
}

function toggleOverviewCardCamera(printer: DashboardPrinter) {
  overviewCardCameraOverrides.value = {
    ...overviewCardCameraOverrides.value,
    [printer.serial]: !overviewCardCameraEnabled(printer)
  };
}

function setOverviewCardView(value: "info" | "camera") {
  overviewCardView.value = value;
  overviewCardCameraOverrides.value = {};
}

function aiLogTime(value?: string) {
  if (!value) return "-";
  const date = new Date(value);
  return Number.isFinite(date.getTime()) ? date.toLocaleString("zh-CN", { hour12: false }) : value;
}

function formatAIDetectionBytes(value: number) {
  const bytes = Math.max(0, Number(value) || 0);
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

async function loadAIDetectionStatus() {
  try {
    const data = await fetchJson<{ printers?: AiDetectionState[] }>("/api/ai-detection/status");
    aiDetectionStates.value = Object.fromEntries((data.printers || []).map((state) => [String(state.serial || "").toUpperCase(), state]).filter(([serial]) => serial));
  } catch (error) {
    console.warn("读取 AI 检测状态失败", error);
  }
}

async function openAIDetectionLogs(printer: DashboardPrinter) {
  aiDetectionLogsPrinter.value = printer;
  aiDetectionLogs.value = [];
  aiDetectionLogsDialogVisible.value = true;
  aiDetectionLogsLoading.value = true;
  try {
    const data = await fetchJson<{ logs?: AiDetectionLog[] }>(`/api/ai-detection/logs?serial=${encodeURIComponent(printer.serial)}&limit=50`);
    aiDetectionLogs.value = data.logs || [];
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取 AI 检测日志失败");
  } finally {
    aiDetectionLogsLoading.value = false;
  }
}

function resetPrinterHarvest(printer: DashboardPrinter) {
  harvestAcknowledged.value = { ...harvestAcknowledged.value, [printer.serial]: printerHarvestSignature(printer) };
  saveHarvestAcknowledged();
  ElMessage.success(`${printerDisplayName(printer)} 已标记收菜完成`);
}

function applyAiDetectionSettings(settings: AiDetectionSettings) {
  aiDetectionConfigured.value = settings;
  overviewAiVisionEnabled.value = Boolean(settings.enabled);
  aiDetectionForm.value = {
    enabled: Boolean(settings.enabled),
    vision_provider: settings.vision_provider || "xiaomi",
    qwen_model: settings.qwen_model || "qwen3-vl-flash", qwen_api_key: "", clear_qwen_api_key: false,
    xiaomi_model: settings.xiaomi_model || "mimo-v2.5",
    xiaomi_api_key: "",
    feishu_webhook_url: "",
    check_interval_seconds: Number(settings.check_interval_seconds || 120),
    confidence_threshold: Number(settings.confidence_threshold || 0.8),
    notify_suspect: Boolean(settings.notify_suspect),
    alert_cooldown_seconds: Number(settings.alert_cooldown_seconds || 1800),
    image_storage_max_mb: Math.round(Number(settings.image_storage_max_bytes || 2147483648) / (1024 * 1024)),
    clear_xiaomi_api_key: false,
    clear_feishu_webhook: false
  };
}

async function loadAiDetectionSettings() {
  aiDetectionLoading.value = true;
  try {
    const data = await fetchJson<{ settings: AiDetectionSettings }>("/api/ai-detection/settings");
    applyAiDetectionSettings(data.settings);
    return data.settings;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取 AI 检测配置失败");
    return null;
  } finally {
    aiDetectionLoading.value = false;
  }
}

async function openAiDetectionSettings(options: { enable?: boolean } = {}) {
  const settings = await loadAiDetectionSettings();
  if (!settings) return;
  if (options.enable) aiDetectionForm.value.enabled = true;
  aiDetectionDialogVisible.value = true;
}

async function setOverviewAiVisionEnabled(value: boolean) {
  if (value) {
    await openAiDetectionSettings({ enable: true });
    return;
  }
  aiDetectionSaving.value = true;
  try {
    const data = await fetchJson<{ settings: AiDetectionSettings }>("/api/ai-detection/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ enabled: false })
    });
    applyAiDetectionSettings(data.settings);
    ElMessage.success("AI 炒面检测已关闭");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "关闭 AI 检测失败");
  } finally {
    aiDetectionSaving.value = false;
  }
}

async function saveAiDetectionSettings() {
  aiDetectionSaving.value = true;
  try {
    const payload = {
      ...aiDetectionForm.value,
      image_storage_max_bytes: aiDetectionForm.value.image_storage_max_mb * 1024 * 1024
    } as Record<string, unknown>;
    delete payload.image_storage_max_mb;
    const data = await fetchJson<{ settings: AiDetectionSettings }>("/api/ai-detection/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    applyAiDetectionSettings(data.settings);
    aiDetectionDialogVisible.value = false;
    ElMessage.success(data.settings.enabled ? "AI 炒面检测已启用" : "AI 检测配置已保存");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存 AI 检测配置失败");
  } finally {
    aiDetectionSaving.value = false;
  }
}

async function testAiDetectionWebhook() {
  aiDetectionTestingWebhook.value = true;
  try {
    const data = await fetchJson<{ message?: string }>("/api/ai-detection/test-webhook", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ feishu_webhook_url: aiDetectionForm.value.feishu_webhook_url })
    });
    ElMessage.success(data.message || "飞书测试消息发送成功");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "飞书测试消息发送失败");
  } finally {
    aiDetectionTestingWebhook.value = false;
  }
}

function printerOverviewState(printer: DashboardPrinter) {
  if (!printer.online) return "offline";
  if (printer.hms?.active || printerStatusKind(printer) === "error") return "error";
  if (printerHarvestPending(printer)) return "harvest";
  if (printer.job?.active || dashboardStatusKey(printer) === "printing") return "printing";
  if (dashboardStatusKey(printer) === "paused") return "paused";
  return "idle";
}

function overviewStateLabel(printer: DashboardPrinter) {
  const labels: Record<string, string> = {
    offline: "离线",
    error: "异常",
    harvest: "待收菜",
    printing: "打印中",
    paused: "暂停",
    idle: "空闲"
  };
  return labels[printerOverviewState(printer)] || "未知";
}

const overviewHarvestPrinters = computed(() => filteredDashboardPrinters.value.filter((printer) => printerHarvestPending(printer)));

const overviewStatusStats = computed(() => [
  { key: "total", label: "全部", value: printers.value.length, className: "total" },
  { key: "online", label: "在线", value: printerSummary.value.online, className: "online" },
  { key: "printing", label: "打印中", value: printerSummary.value.printing, className: "printing" },
  { key: "harvest", label: "待收菜", value: printerSummary.value.harvest, className: "harvest" },
  { key: "offline", label: "离线", value: printerSummary.value.offline, className: "offline" },
  { key: "error", label: "异常", value: printerSummary.value.error, className: "error" }
]);

function overviewHmsText(printer: DashboardPrinter) {
  const first = printer.hms?.items?.[0];
  return first ? `${first.hms_code || first.code || "HMS"} · ${hmsChineseNote(first) || "设备异常"}` : printer.hms?.label || offlineReason(printer) || "状态异常";
}

function cloudAccountLabel(account?: CloudAccount | CloudSessionPublic | null) {
  if (!account) return "";
  return account.label || account.display_name || account.username || "";
}

const headerSessionLabel = computed(() => {
  const label = cloudAccountLabel(sessionInfo.value);
  if (label) return `已登录：${label}`;
  return sessionInfo.value?.has_access_token ? "已登录拓竹账号" : "未登录拓竹账号";
});

const modelSummary = computed(() => {
  const total = models.value.length;
  const versions = models.value.reduce((sum, model) => sum + Number(model.version_count || 0), 0);
  const success = models.value.reduce((sum, model) => sum + Number(model.total_success_count || 0), 0);
  return { total, versions, success };
});

const activeCollection = computed(() =>
  modelCollections.value.find((collection) => Number(collection.id) === Number(activeCollectionId.value)) || null
);

const collectionScopedModels = computed(() => {
  if (!activeCollectionId.value) return models.value.filter((model) => !model.collection_id);
  return models.value.filter((model) => Number(model.collection_id) === Number(activeCollectionId.value));
});

function modelTimeValue(model: ModelItem, key: "created_at" | "updated_at") {
  const timestamp = Date.parse(String(model[key] || ""));
  return Number.isFinite(timestamp) ? timestamp : 0;
}

function modelNameValue(model: ModelItem) {
  return String(model.name || "").trim();
}

const sortedModels = computed(() => {
  const items = [...collectionScopedModels.value];
  return items.sort((left, right) => {
    if (modelSort.value === "name_asc") {
      return modelNameValue(left).localeCompare(modelNameValue(right), "zh-CN") || left.id - right.id;
    }
    if (modelSort.value === "success_desc") {
      return Number(right.total_success_count || 0) - Number(left.total_success_count || 0) || modelTimeValue(right, "updated_at") - modelTimeValue(left, "updated_at");
    }
    if (modelSort.value === "versions_desc") {
      return Number(right.version_count || 0) - Number(left.version_count || 0) || modelTimeValue(right, "updated_at") - modelTimeValue(left, "updated_at");
    }
    if (modelSort.value === "created_desc") {
      return modelTimeValue(right, "created_at") - modelTimeValue(left, "created_at") || right.id - left.id;
    }
    return modelTimeValue(right, "updated_at") - modelTimeValue(left, "updated_at") || right.id - left.id;
  });
});

const pagedModels = computed(() => {
  const start = (modelPage.value - 1) * modelPageSize.value;
  return sortedModels.value.slice(start, start + modelPageSize.value);
});

function modelSortLabel() {
  const labels: Record<string, string> = {
    updated_desc: "最近更新",
    created_desc: "最近创建",
    name_asc: "名称 A-Z",
    success_desc: "成功打印多",
    versions_desc: "版本多"
  };
  return labels[modelSort.value] || "最近更新";
}

const modelFilterSummary = computed(() => {
  const parts = [];
  if (modelQuery.value.trim()) parts.push(`关键词 ${modelQuery.value.trim()}`);
  if (selectedGroups.value.length) parts.push(`分组 ${selectedGroups.value.length} 个`);
  if (selectedTags.value.length) parts.push(`标签 ${selectedTags.value.length} 个`);
  if (activeCollection.value) parts.unshift(`合集 ${activeCollection.value.name}`);
  const scope = parts.length ? `已应用：${parts.join(" / ")}` : "未加入合集";
  return `${scope} · 当前 ${sortedModels.value.length} 个 · ${modelSortLabel()} · 第 ${modelPage.value} 页`;
});

const selectedModelIdList = computed(() =>
  Object.entries(selectedModelIds.value)
    .filter(([, selected]) => selected)
    .map(([id]) => Number(id))
    .filter((id) => Number.isFinite(id))
);

const activeModelStats = computed(() => {
  const model = activeModel.value;
  return {
    versions: Number(model?.version_count || model?.versions?.length || 0),
    batches: Number(model?.total_print_jobs || model?.print_history?.total_jobs || 0),
    success: Number(model?.print_history?.success_count ?? model?.total_success_count ?? 0),
    failed: Number(model?.print_history?.failed_count ?? model?.total_failed_count ?? 0)
  };
});

function cloudPrinterSearchText(printer: CloudPrinter) {
  return [
    printer.cloud_name,
    printer.name,
    printer.model,
    printer.serial,
    printer.imported ? "已导入" : "未导入",
    printer.online ? "在线" : "未知 离线"
  ]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}

const filteredCloudPrinters = computed(() => {
  const query = cloudQuery.value.trim().toLowerCase();
  return [...cloudPrinters.value]
    .filter((printer) => {
      const statusOk =
        cloudStatus.value === "all" ||
        (cloudStatus.value === "unimported" && !printer.imported) ||
        (cloudStatus.value === "imported" && printer.imported) ||
        (cloudStatus.value === "online" && printer.online) ||
        (cloudStatus.value === "offline" && !printer.online);
      const queryOk = !query || cloudPrinterSearchText(printer).includes(query);
      return statusOk && queryOk;
    })
    .sort((left, right) => {
      if (left.imported !== right.imported) return left.imported ? 1 : -1;
      if (left.online !== right.online) return left.online ? -1 : 1;
      return String(left.cloud_name || left.name || left.serial).localeCompare(String(right.cloud_name || right.name || right.serial), "zh-CN");
    });
});

const cloudImportStats = computed(() => {
  const visible = filteredCloudPrinters.value;
  return {
    total: cloudPrinters.value.length,
    visible: visible.length,
    unimported: cloudPrinters.value.filter((printer) => !printer.imported).length,
    visibleUnimported: visible.filter((printer) => !printer.imported).length,
    selected: selectedCloudSerials.value.length
  };
});

function setViewHash(view: ActiveView, replace = false) {
  const hash = `#${view}`;
  if (window.location.hash === hash) return;
  if (replace) {
    window.history.replaceState(null, "", hash);
  } else {
    window.history.pushState(null, "", hash);
  }
}

function selectView(index: string, options: { updateHash?: boolean; replaceHash?: boolean } = {}) {
  activeView.value = normalizeView(index);
  if (options.updateHash !== false) {
    setViewHash(activeView.value, Boolean(options.replaceHash));
  }
  if ((activeView.value === "dashboard" || activeView.value === "overview") && !printers.value.length) {
    void loadPrinters();
    scheduleDashboardEnterRefresh();
  }
  if (activeView.value === "models" && !models.value.length) {
    loadModels();
  }
  if (activeView.value === "slicer" && !slicerDrafts.value.length) {
    loadSlicerSettings();
    loadSlicerPresets();
    loadSlicerWorkspace();
  }
  if (activeView.value === "account" && !cloudPrinters.value.length && sessionInfo.value?.has_access_token) {
    if (!cloudAccounts.value.length) {
      loadCloudAccounts();
    }
    loadCloudPrinters();
  }
  if (activeView.value === "account") void loadPrinterDebugSettings();
  if (activeView.value === "dashboard" || activeView.value === "overview") {
    scheduleDashboardEnterRefresh();
  }
}

function syncViewFromHash() {
  selectView(window.location.hash || "dashboard", { updateHash: false });
}

function updateShellNavScroll() {
  const nav = shellNav.value;
  if (!nav) {
    shellNavOverflow.value = false;
    shellNavCanLeft.value = false;
    shellNavCanRight.value = false;
    return;
  }
  const max = Math.max(0, nav.scrollWidth - nav.clientWidth);
  shellNavOverflow.value = max > 2;
  shellNavCanLeft.value = nav.scrollLeft > 2;
  shellNavCanRight.value = nav.scrollLeft < max - 2;
}

function scrollShellNav(direction: number) {
  const nav = shellNav.value;
  if (!nav) return;
  const distance = Math.max(180, Math.floor(nav.clientWidth * 0.72));
  nav.scrollBy({ left: direction * distance, behavior: "smooth" });
}

function handleShellNavWheel(event: WheelEvent) {
  const nav = shellNav.value;
  if (!nav || nav.scrollWidth <= nav.clientWidth + 1) return;
  if (Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
  nav.scrollLeft += event.deltaY;
  event.preventDefault();
}

function revealActiveShellNav() {
  const nav = shellNav.value;
  const active = nav?.querySelector<HTMLElement>(".shell-nav-item.active");
  if (!nav || !active) return;
  const navRect = nav.getBoundingClientRect();
  const activeRect = active.getBoundingClientRect();
  if (activeRect.left < navRect.left + 8) {
    nav.scrollBy({ left: activeRect.left - navRect.left - 12, behavior: "smooth" });
  } else if (activeRect.right > navRect.right - 8) {
    nav.scrollBy({ left: activeRect.right - navRect.right + 12, behavior: "smooth" });
  }
}

async function syncShellNavPosition(revealActive: boolean) {
  updateShellNavScroll();
  await nextTick();
  updateShellNavScroll();
  if (revealActive) {
    revealActiveShellNav();
    await nextTick();
    updateShellNavScroll();
  }
}

async function fetchJson<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, init);
  const data = await response.json().catch(() => ({}));
  if (response.status === 401) {
    redirectToSystemLogin(data?.login_url);
  }
  if (!response.ok || data?.ok === false) {
    recordResult(`接口失败 ${new URL(url, window.location.origin).pathname}`, data, false);
    throw new Error(data?.error || data?.detail || "请求失败");
  }
  return data as T;
}

async function responseError(response: Response) {
  const data = (await response.json().catch(() => ({}))) as ApiErrorPayload;
  if (typeof data.detail === "string" && data.detail.trim()) return data.detail;
  if (Array.isArray(data.detail)) {
    const message = data.detail.map((item) => item.msg || item.detail || "").filter(Boolean).join("；");
    if (message) return message;
  }
  return data.error || `请求失败 HTTP ${response.status}`;
}

function redirectToSystemLogin(loginUrl?: string) {
  const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  window.location.href = loginUrl || `/login?next=${encodeURIComponent(current || "/ui")}`;
}

async function logoutSystem() {
  try {
    await fetch("/api/auth/logout", { method: "POST" });
  } finally {
    window.location.href = "/login";
  }
}

function apiErrorMessage(data: unknown, fallback: string) {
  if (!data || typeof data !== "object") return fallback;
  const payload = data as ApiErrorPayload;
  if (typeof payload.error === "string" && payload.error) return payload.error;
  if (typeof payload.detail === "string" && payload.detail) return payload.detail;
  if (Array.isArray(payload.detail) && payload.detail.length) {
    return payload.detail.map((item) => item.msg || item.detail || JSON.stringify(item)).join("；");
  }
  return fallback;
}

function redactResult(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map((item) => redactResult(item));
  }
  if (value && typeof value === "object") {
    const result: Record<string, unknown> = {};
    Object.entries(value as Record<string, unknown>).forEach(([key, item]) => {
      const normalized = key.toLowerCase();
      const compact = normalized.replace(/[^a-z0-9]/g, "");
      if (
        normalized.includes("token") ||
        normalized.includes("access_code") ||
        compact.includes("accesscode") ||
        normalized.includes("password") ||
        normalized.includes("authorization") ||
        normalized.includes("cookie") ||
        normalized.includes("secret")
      ) {
        result[key] = item ? "***" : item;
      } else {
        result[key] = redactResult(item);
      }
    });
    return result;
  }
  return value;
}

function recordResult(title: string, data: unknown, ok = true) {
  lastResult.value = {
    title,
    ok,
    data: redactResult(data),
    at: new Date().toLocaleString("zh-CN", { hour12: false })
  };
}

function resultText() {
  return lastResult.value ? JSON.stringify(lastResult.value.data, null, 2) : "暂无操作结果";
}

async function copyLastResult() {
  if (!lastResult.value) {
    ElMessage.info("暂无操作结果");
    return;
  }
  try {
    await navigator.clipboard.writeText(resultText());
    ElMessage.success("最近操作已复制");
  } catch {
    ElMessage.warning("当前浏览器不允许写入剪贴板");
  }
}

function clearLastResult() {
  lastResult.value = null;
  resultDrawerVisible.value = false;
}

function openPreview(title: string, src: string, meta = "") {
  if (!src) return;
  imagePreview.value = { title, src, meta };
  previewDialogVisible.value = true;
}

function readRefreshSeconds(key: string, fallback: number) {
  const value = Number.parseInt(window.localStorage.getItem(key) || "", 10);
  return Number.isFinite(value) && value >= 0 ? value : fallback;
}

function readDashboardGroupFilter() {
  try {
    const value = JSON.parse(window.localStorage.getItem(DASHBOARD_GROUP_FILTER_KEY) || "{}");
    const group = String(value?.group || "").trim();
    const expiresAt = Number(value?.expires_at || 0);
    if (!group || !Number.isFinite(expiresAt) || expiresAt <= Date.now()) {
      window.localStorage.removeItem(DASHBOARD_GROUP_FILTER_KEY);
      return "__all__";
    }
    return group;
  } catch {
    window.localStorage.removeItem(DASHBOARD_GROUP_FILTER_KEY);
    return "__all__";
  }
}

function saveDashboardGroupFilter(group: string) {
  const value = String(group || "__all__").trim() || "__all__";
  try {
    window.localStorage.setItem(
      DASHBOARD_GROUP_FILTER_KEY,
      JSON.stringify({ group: value, expires_at: Date.now() + DASHBOARD_GROUP_FILTER_TTL_MS })
    );
  } catch {
    // Keep the selected group for this session when browser storage is unavailable.
  }
}

function dashboardGroupExists(group: string) {
  return group === "__all__" || dashboardGroups.value.some((item) => item.name === group);
}

function readStorageCollapsed() {
  try {
    const value = JSON.parse(window.localStorage.getItem(STORAGE_COLLAPSED_KEY) || "{}");
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

function saveStorageCollapsed() {
  window.localStorage.setItem(STORAGE_COLLAPSED_KEY, JSON.stringify(storageCollapsed.value));
}

function readSlicerRecentJobsCollapsed() {
  return window.localStorage.getItem(SLICER_RECENT_JOBS_COLLAPSED_KEY) !== "0";
}

function toggleSlicerRecentJobsCollapsed() {
  slicerRecentJobsCollapsed.value = !slicerRecentJobsCollapsed.value;
  if (!slicerRecentJobsCollapsed.value) slicerRecentJobsVisibleCount.value = SLICER_RECENT_JOBS_PAGE_SIZE;
  window.localStorage.setItem(
    SLICER_RECENT_JOBS_COLLAPSED_KEY,
    slicerRecentJobsCollapsed.value ? "1" : "0"
  );
}

function defaultBatchPrintOptions(): BatchPrintOptions {
  return { bed_leveling: false, flow_cali: false, vibration_cali: false, timelapse: false };
}

function readBatchPrintOptions() {
  try {
    const value = JSON.parse(window.localStorage.getItem(BATCH_PRINT_OPTIONS_KEY) || "{}");
    if (!value || typeof value !== "object" || Array.isArray(value)) return defaultBatchPrintOptions();
    return {
      ...defaultBatchPrintOptions(),
      bed_leveling: Boolean(value.bed_leveling),
      flow_cali: Boolean(value.flow_cali),
      vibration_cali: Boolean(value.vibration_cali),
      timelapse: Boolean(value.timelapse)
    };
  } catch {
    return defaultBatchPrintOptions();
  }
}

function saveBatchPrintOptions() {
  try {
    window.localStorage.setItem(BATCH_PRINT_OPTIONS_KEY, JSON.stringify(batchPrintOptions.value));
  } catch {
    // Ignore localStorage write failures so printing remains usable in restricted browser modes.
  }
}

function storagePanelCollapsed(serial: string) {
  return storageCollapsed.value[serial] ?? true;
}

function toggleStoragePanel(serial: string) {
  storageCollapsed.value = { ...storageCollapsed.value, [serial]: !storagePanelCollapsed(serial) };
  saveStorageCollapsed();
}

function nowLabel() {
  return new Date().toLocaleString("zh-CN", { hour12: false });
}

function setDashboardRefreshSeconds(value: number) {
  dashboardRefreshSeconds.value = Number.isFinite(value) && value >= 0 ? value : 5;
  window.localStorage.setItem(REFRESH_SECONDS_KEY, String(dashboardRefreshSeconds.value));
  if (dashboardRefreshSeconds.value <= 0) {
    clearDashboardFollowupReloads();
  }
  scheduleDashboardRefresh();
}

function setSnapshotRefreshSeconds(value: number) {
  snapshotRefreshSeconds.value = Number.isFinite(value) && value >= 0 ? value : 5;
  window.localStorage.setItem(SNAPSHOT_SECONDS_KEY, String(snapshotRefreshSeconds.value));
  scheduleSnapshotRefresh();
}

function setCloudCameraAutoRefreshEnabled(value: boolean) {
  cloudCameraAutoRefreshEnabled.value = value;
  try {
    window.localStorage.setItem(CLOUD_CAMERA_AUTO_REFRESH_KEY, value ? "1" : "0");
  } catch {
    // Keep the runtime choice when browser storage is unavailable.
  }
  if (value) {
    queueVisibleCloudSnapshots();
    return;
  }
  cloudSnapshotQueue.splice(0);
  cloudSnapshotQueued.clear();
  cloudSnapshotControllers.forEach((controller) => controller.abort());
  cloudSnapshotControllers.clear();
  Object.keys(cloudSnapshotRequestSeq).forEach((serial) => {
    cloudSnapshotRequestSeq[serial] += 1;
  });
}

function resetCloudCameraStateForAccountSwitch() {
  cloudSnapshotGeneration += 1;
  cloudCameraProbeRequestSeq += 1;
  cloudSnapshotQueue.splice(0);
  cloudSnapshotQueued.clear();
  cloudSnapshotControllers.forEach((controller) => controller.abort());
  cloudSnapshotControllers.clear();
  cloudSnapshotInFlight.clear();
  visibleDashboardSerials.clear();
  cloudSnapshotActiveRequests = 0;
  Object.keys(cloudSnapshotRequestSeq).forEach((serial) => {
    cloudSnapshotRequestSeq[serial] += 1;
  });
  Object.values(cloudSnapshotUrls.value).forEach((url) => {
    if (url.startsWith("blob:")) URL.revokeObjectURL(url);
  });
  Object.keys(cloudSnapshotFailureStartedAt).forEach((serial) => {
    delete cloudSnapshotFailureStartedAt[serial];
  });
  cloudSnapshotUrls.value = {};
  cloudSnapshotStates.value = {};
  videoDialogVisible.value = false;
  activePrinter.value = null;
  axisDialogVisible.value = false;
  axisPrinter.value = null;
  axisCommandLoading.value = "";
  cloudCameraProbeVisible.value = false;
  cloudCameraProbeLoading.value = false;
  cloudCameraProbePrinter.value = null;
  cloudCameraProbeResult.value = null;
  cloudCameraProbeStream.value = null;
  stopCloudCameraStream();
}

function autoRefreshPaused() {
  return Boolean(
    temperatureDialogVisible.value ||
      videoDialogVisible.value ||
      axisDialogVisible.value ||
      uploadDialogVisible.value ||
      batchDialogVisible.value ||
      storagePrintDialogVisible.value ||
      orderDialogVisible.value ||
      groupDialogVisible.value ||
      createDialogVisible.value ||
      modelImportPreviewDialogVisible.value ||
      detailDrawerVisible.value
  );
}

function dashboardAutoSyncIntervalMs() {
  if (dashboardRefreshSeconds.value <= 0) return 0;
  if (dashboardNeedsLocalRecovery.value) return DASHBOARD_LOCAL_RECOVERY_INTERVAL_MS;
  return Math.max(DASHBOARD_AUTO_SYNC_MIN_INTERVAL_MS, dashboardRefreshSeconds.value * 1000);
}

const dashboardNeedsLocalRecovery = computed(() =>
  printers.value.some(
    (printer) => Boolean(printer.online && !printer.local_mqtt_enabled && printer.host && printer.has_access_code)
  )
);

function dashboardTickIntervalMs() {
  if (dashboardRefreshSeconds.value <= 0) return 0;
  const configured = dashboardRefreshSeconds.value * 1000;
  return dashboardNeedsLocalRecovery.value ? Math.min(configured, DASHBOARD_LOCAL_RECOVERY_INTERVAL_MS) : configured;
}

function clearDashboardFollowupReloads() {
  dashboardFollowupReloadTimers.forEach((timer) => window.clearTimeout(timer));
  dashboardFollowupReloadTimers = [];
}

function scheduleDashboardFollowupReloads(delaysMs: number[]) {
  clearDashboardFollowupReloads();
  dashboardFollowupReloadTimers = delaysMs.map((delayMs) =>
    window.setTimeout(() => {
      if (!["dashboard", "overview"].includes(activeView.value) || autoRefreshPaused()) return;
      loadPrinters({ silent: true });
    }, delayMs)
  );
}

async function runDashboardRefreshTick() {
  if (!["dashboard", "overview"].includes(activeView.value) || autoRefreshPaused()) return;
  await loadPrinters({ silent: true });
  const intervalMs = dashboardAutoSyncIntervalMs();
  if (!intervalMs) return;
  const now = Date.now();
  if (now - lastDashboardAutoSyncAt < intervalMs) return;
  lastDashboardAutoSyncAt = now;
  await startDashboardBackgroundRefresh({
    silent: true,
    reloadDelayMs: 1200,
    followupReloadDelaysMs: [3200, 6500]
  });
}

function scheduleDashboardRefresh() {
  const intervalMs = dashboardTickIntervalMs();
  if (dashboardRefreshTimer && dashboardTimerIntervalMs === intervalMs) return;
  if (dashboardRefreshTimer) {
    window.clearInterval(dashboardRefreshTimer);
    dashboardRefreshTimer = undefined;
  }
  dashboardTimerIntervalMs = intervalMs;
  if (!intervalMs) return;
  dashboardRefreshTimer = window.setInterval(() => {
    if (loadingPrinters.value || dashboardLoadInFlight) return;
    runDashboardRefreshTick();
  }, intervalMs);
}

function scheduleSnapshotRefresh() {
  if (snapshotRefreshTimer) {
    window.clearInterval(snapshotRefreshTimer);
    snapshotRefreshTimer = undefined;
  }
  if (snapshotRefreshSeconds.value <= 0) return;
  snapshotRefreshTimer = window.setInterval(() => {
    if (!["dashboard", "overview"].includes(activeView.value) || videoDialogVisible.value || axisDialogVisible.value) return;
    printers.value.filter((printer) => printerSnapshotEnabled(printer)).forEach((printer) => refreshSnapshot(printer.serial));
    queueVisibleCloudSnapshots();
  }, snapshotRefreshSeconds.value * 1000);
}

function mergeDashboardPrinters(nextPrinters: DashboardPrinter[]) {
  const currentBySerial = new Map(printers.value.map((printer) => [printer.serial, printer]));
  printers.value = nextPrinters.map((nextPrinter) => {
    const current = currentBySerial.get(nextPrinter.serial);
    if (!current) return nextPrinter;
    Object.assign(current, nextPrinter);
    return current;
  });
}

async function loadPrinters(options: { silent?: boolean } = {}) {
  const silent = Boolean(options.silent);
  if (dashboardLoadInFlight) return;
  dashboardLoadInFlight = true;
  if (!silent) loadingPrinters.value = true;
  let reloadWithDefaultGroup = false;
  try {
    const url = new URL("/api/ui/dashboard", window.location.origin);
    url.searchParams.set("group", selectedDashboardGroup.value);
    const data = await fetchJson<{
      printers: DashboardPrinter[];
      groups: DashboardGroup[];
      selected_group: string;
      events?: EventItem[];
      session?: CloudSessionPublic | null;
      cloud_accounts?: CloudAccount[];
      cloud_printer_cache?: { printers?: CloudPrinter[]; refreshed_at?: string; last_error?: string };
    }>(url.toString());
    mergeDashboardPrinters(data.printers || []);
    void loadAIDetectionStatus();
    scheduleDashboardRefresh();
    dashboardLoadedAt.value = nowLabel();
    seedStoragePanels(data.printers || []);
    dashboardGroups.value = data.groups || [];
    events.value = data.events || [];
    if (!dashboardGroupExists(selectedDashboardGroup.value)) {
      selectedDashboardGroup.value = "__all__";
      saveDashboardGroupFilter("__all__");
      reloadWithDefaultGroup = true;
    }
    sessionInfo.value = data.session || null;
    cloudAccounts.value = data.cloud_accounts || cloudAccounts.value;
    if (data.session?.has_access_token) {
      loginFormVisible.value = false;
    }
    if (data.cloud_printer_cache) {
      setCloudPrinterList(data.cloud_printer_cache.printers || [], { preserveExistingEmpty: true, preserveSelection: true });
      cloudCache.value = {
        refreshed_at: data.cloud_printer_cache.refreshed_at || "",
        last_error: data.cloud_printer_cache.last_error || ""
      };
    }
  } catch (error) {
    if (!silent) ElMessage.error(error instanceof Error ? error.message : "读取打印机失败");
  } finally {
    dashboardLoadInFlight = false;
    if (!silent) loadingPrinters.value = false;
  }
  if (reloadWithDefaultGroup) {
    await loadPrinters({ silent });
  }
}

function setActionLoading(key: string, value: boolean) {
  actionLoading.value = { ...actionLoading.value, [key]: value };
}

function actionKey(printer: DashboardPrinter, action: string) {
  return `${printer.serial}:${action}`;
}

function isActionLoading(printer: DashboardPrinter, action: string) {
  return Boolean(actionLoading.value[actionKey(printer, action)]);
}

function postFormJson<T>(url: string, form: Record<string, string | number | boolean | null | undefined> = {}) {
  const body = new FormData();
  Object.entries(form).forEach(([key, value]) => {
    if (value === null || value === undefined || value === "") return;
    body.append(key, String(value));
  });
  return fetchJson<T>(url, { method: "POST", body });
}

function wait(ms: number) {
  return new Promise<void>((resolve) => {
    window.setTimeout(resolve, ms);
  });
}

function patchPrinter(serial: string, updater: (printer: DashboardPrinter) => DashboardPrinter) {
  printers.value = printers.value.map((printer) => (printer.serial === serial ? updater(printer) : printer));
}

function speedPreset(level: number) {
  const presets: Record<number, { label: string; percent: number }> = {
    1: { label: "静音", percent: 50 },
    2: { label: "标准", percent: 100 },
    3: { label: "运动", percent: 124 },
    4: { label: "狂暴", percent: 166 }
  };
  return presets[level] || { label: "未知", percent: 0 };
}

function numericTemperature(value: string | number | null | undefined) {
  if (value === null || value === undefined || value === "") return null;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : null;
}

function normalizedTemperatureValue(value: string | number | null | undefined) {
  const parsed = numericTemperature(value);
  return parsed === null ? "" : String(parsed);
}

function changedTemperatureFields() {
  const result: { nozzle_temp?: string; bed_temp?: string } = {};
  const currentNozzle = normalizedTemperatureValue(temperatureForm.value.nozzle_temp);
  const originalNozzle = normalizedTemperatureValue(temperatureOriginal.value.nozzle_temp);
  const currentBed = normalizedTemperatureValue(temperatureForm.value.bed_temp);
  const originalBed = normalizedTemperatureValue(temperatureOriginal.value.bed_temp);
  if (currentNozzle && currentNozzle !== originalNozzle) result.nozzle_temp = currentNozzle;
  if (currentBed && currentBed !== originalBed) result.bed_temp = currentBed;
  return result;
}

function applyLocalCommandFeedback(printer: DashboardPrinter, command: string) {
  if (command === "light-on" || command === "light-off") {
    const lightOn = command === "light-on";
    patchPrinter(printer.serial, (item) => ({ ...item, light: { ...(item.light || {}), on: lightOn, mode: lightOn ? "开" : "关" } }));
    return;
  }
  if (command === "pause" || command === "resume") {
    const state = command === "pause" ? "paused" : "running";
    const label = command === "pause" ? "暂停" : "打印中";
    patchPrinter(printer.serial, (item) => ({
      ...item,
      print_status: label,
      job: {
        ...(item.job || {}),
        active: true,
        status: { ...(item.job?.status || {}), state, label }
      }
    }));
  }
}

function applyLocalSpeedFeedback(printer: DashboardPrinter, level: number) {
  const preset = speedPreset(level);
  patchPrinter(printer.serial, (item) => ({ ...item, speed: { ...(item.speed || {}), level, label: preset.label, percent: preset.percent } }));
}

function fanList(printer: DashboardPrinter) {
  const fallback = [
    { key: "part", label: "部件风扇", percent: 0, known: false },
    { key: "aux", label: "辅助风扇", percent: 0, known: false },
    { key: "chamber", label: "机箱风扇", percent: 0, known: false }
  ];
  const fans = Array.isArray(printer.fans) ? printer.fans : [];
  return fallback.map((item) => ({ ...item, ...(fans.find((fan) => fan.key === item.key) || {}) }));
}

function applyLocalFanFeedback(printer: DashboardPrinter, fanKey: string, percent: number) {
  patchPrinter(printer.serial, (item) => ({
    ...item,
    fans: fanList(item).map((fan) => (fan.key === fanKey ? { ...fan, percent, known: true } : fan))
  }));
}

function fanActionKey(fanKey?: string, percent?: number) {
  return `fan-${fanKey || "unknown"}-${percent ?? ""}`;
}

function fanEditorKey(printer: DashboardPrinter, fanKey?: string) {
  return `${printer.serial}:${fanKey || "unknown"}`;
}

function clampFanPercent(value: unknown) {
  const parsed = Number(value);
  if (!Number.isFinite(parsed)) return 0;
  return Math.min(100, Math.max(0, Math.round(parsed)));
}

function openFanEditor(printer: DashboardPrinter, fan: { key?: string; percent?: number }) {
  if (!printer.online || !fan.key) return;
  fanEditorVisibleKey.value = fanEditorKey(printer, fan.key);
  fanEditorPercent.value = clampFanPercent(fan.percent ?? 0);
  fanEditorTarget.value = { serial: printer.serial, fanKey: fan.key };
}

function closeFanEditor() {
  fanEditorVisibleKey.value = "";
  fanEditorTarget.value = null;
}

async function submitFanEditor() {
  const target = fanEditorTarget.value;
  if (!target) return;
  const printer = printers.value.find((item) => item.serial === target.serial);
  if (!printer) {
    closeFanEditor();
    return;
  }
  const ok = await setPrinterFan(printer, target.fanKey, clampFanPercent(fanEditorPercent.value));
  if (ok) closeFanEditor();
}

function applyLocalTemperatureFeedback(printer: DashboardPrinter) {
  const nozzleTarget = numericTemperature(temperatureForm.value.nozzle_temp);
  const bedTarget = numericTemperature(temperatureForm.value.bed_temp);
  if (nozzleTarget === null && bedTarget === null) return;
  patchPrinter(printer.serial, (item) => ({
    ...item,
    temperature: {
      ...(item.temperature || {}),
      nozzle_target: nozzleTarget ?? item.temperature?.nozzle_target ?? null,
      bed_target: bedTarget ?? item.temperature?.bed_target ?? null
    }
  }));
}

function commandStatusSource(printer: DashboardPrinter, data: unknown): "local" | "cloud" {
  const source = typeof data === "object" && data !== null && "source" in data ? String((data as { source?: unknown }).source || "") : "";
  if (source.includes("cloud")) return "cloud";
  return printer.local_mqtt_enabled ? "local" : "cloud";
}

async function syncPrinterAfterAction(
  printer: DashboardPrinter,
  label: string,
  options: { delayMs?: number; refreshSnapshot?: boolean; statusSource?: "local" | "cloud" } = {}
) {
  if (options.refreshSnapshot) {
    refreshSnapshotAfterAction(printer.serial);
  }
  const delayMs = options.delayMs ?? 700;
  if (delayMs > 0) await wait(delayMs);
  const useCloud = options.statusSource === "cloud";
  const endpoint = useCloud ? "cloud-status" : "local-status";
  const sourceLabel = useCloud ? "云 MQTT" : "本地状态";
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/${endpoint}`, { method: "POST" });
    recordResult(`${printerDisplayName(printer)} ${label}后${sourceLabel}校准`, data);
  } catch (error) {
    ElMessage.warning(`命令已下发，但${sourceLabel}校准失败：${error instanceof Error ? error.message : "可手动刷新状态重试"}`);
  } finally {
    await loadPrinters();
  }
}

function scheduleDashboardEnterRefresh() {
  if (dashboardEnterRefreshTimer) {
    window.clearTimeout(dashboardEnterRefreshTimer);
    dashboardEnterRefreshTimer = undefined;
  }
  if (!["dashboard", "overview"].includes(activeView.value)) return;
  const now = Date.now();
  if (now - lastDashboardEnterRefreshAt < DASHBOARD_ENTER_REFRESH_COOLDOWN_MS) return;
  dashboardEnterRefreshTimer = window.setTimeout(async () => {
    dashboardEnterRefreshTimer = undefined;
    if (activeView.value !== "dashboard" || autoRefreshPaused()) return;
    lastDashboardEnterRefreshAt = Date.now();
    await startDashboardBackgroundRefresh({ silent: true, reloadDelayMs: 2600, followupReloadDelaysMs: [2600, 6000, 9000] });
  }, DASHBOARD_ENTER_REFRESH_DELAY_MS);
}

async function startDashboardBackgroundRefresh(options: { silent?: boolean; force?: boolean; reloadDelayMs?: number; followupReloadDelaysMs?: number[] } = {}) {
  const silent = Boolean(options.silent);
  const reloadDelayMs = options.reloadDelayMs ?? 1200;
  if (!silent) dashboardSyncStatus.value = "后台同步中...";
  try {
    const url = new URL("/api/dashboard/refresh", window.location.origin);
    url.searchParams.set("group", selectedDashboardGroup.value);
    if (options.force) url.searchParams.set("force", "1");
    const response = await fetchJson<{ group?: string; count?: number; scheduled?: boolean }>(url.toString(), { method: "POST" });
    dashboardSyncStatus.value = response.scheduled ? "后台同步已启动" : "后台同步进行中";
    if (!silent) {
      recordResult("后台同步", response);
      const groupLabel = selectedDashboardGroup.value === "__all__" ? "全部分组" : selectedDashboardGroup.value;
      ElMessage.success(`${response.scheduled ? "已开始后台刷新" : "刷新任务已在进行"}：${groupLabel}`);
    }
    const followupReloadDelaysMs = options.followupReloadDelaysMs ?? [reloadDelayMs];
    scheduleDashboardFollowupReloads(followupReloadDelaysMs.length ? followupReloadDelaysMs : [reloadDelayMs]);
    return true;
  } catch (error) {
    dashboardSyncStatus.value = `后台同步启动失败：${error instanceof Error ? error.message : "请求失败"}`;
    if (!silent) ElMessage.error(error instanceof Error ? error.message : "后台同步启动失败");
    return false;
  }
}

async function refreshAllPrinters() {
  await startDashboardBackgroundRefresh({ force: true, followupReloadDelaysMs: [1200, 3600, 7000] });
}

async function changeDashboardGroup() {
  saveDashboardGroupFilter(selectedDashboardGroup.value);
  await loadPrinters();
  lastDashboardEnterRefreshAt = Date.now();
  await startDashboardBackgroundRefresh({ silent: true, reloadDelayMs: 1200, followupReloadDelaysMs: [1400, 3600, 7000] });
}

function dashboardPrinterSelector(serial: string) {
  const escaped = typeof CSS !== "undefined" && CSS.escape ? CSS.escape(serial) : serial.replace(/(["\\])/g, "\\$1");
  return `[data-printer-serial="${escaped}"]`;
}

async function focusDashboardPrinter(serial: string) {
  focusedDashboardSerial.value = serial;
  await nextTick();
  const target = document.querySelector<HTMLElement>(dashboardPrinterSelector(serial));
  if (target) {
    target.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
  }
  window.setTimeout(() => {
    if (focusedDashboardSerial.value === serial) focusedDashboardSerial.value = "";
  }, 2600);
}

async function openDashboardFromOverview(printer: DashboardPrinter) {
  const targetGroup = printer.machine_group || "__all__";
  dashboardStatus.value = "all";
  dashboardQuery.value = "";
  activeView.value = "dashboard";
  setViewHash("dashboard");
  if (targetGroup && targetGroup !== selectedDashboardGroup.value) {
    selectedDashboardGroup.value = targetGroup;
    saveDashboardGroupFilter(targetGroup);
    await loadPrinters();
  }
  await focusDashboardPrinter(printer.serial);
}

async function refreshPrinter(printer: DashboardPrinter, mode: "refresh" | "cloud-status" | "local-status") {
  const key = actionKey(printer, mode);
  setActionLoading(key, true);
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/${mode}`, { method: "POST" });
    recordResult(`${printerDisplayName(printer)} 状态刷新`, data);
    ElMessage.success("状态已刷新");
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "状态刷新失败");
    await loadPrinters();
  } finally {
    setActionLoading(key, false);
  }
}

async function runPrinterCommand(printer: DashboardPrinter, command: string) {
  if (command === "stop") {
    try {
      await ElMessageBox.confirm(`确认停止「${printerDisplayName(printer)}」当前打印？`, "停止打印", {
        type: "warning",
        confirmButtonText: "停止",
        cancelButtonText: "取消"
      });
    } catch {
      return;
    }
  }
  const key = actionKey(printer, command);
  setActionLoading(key, true);
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/command/${command}`, { method: "POST" });
    recordResult(`${printerDisplayName(printer)} 命令 ${command}`, data);
    ElMessage.success("命令已下发");
    if (command === "light-on" || command === "light-off") {
      setActionLoading(key, false);
      applyLocalCommandFeedback(printer, command);
      await syncPrinterAfterAction(printer, command, { refreshSnapshot: true, statusSource: commandStatusSource(printer, data) });
      return;
    }
    applyLocalCommandFeedback(printer, command);
    const statusSource = commandStatusSource(printer, data);
    await syncPrinterAfterAction(printer, command, { statusSource, delayMs: statusSource === "cloud" ? 1500 : 700 });
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "命令下发失败");
  } finally {
    setActionLoading(key, false);
  }
}

async function setPrinterFan(printer: DashboardPrinter, fanKey: string, percent: number) {
  const normalizedPercent = clampFanPercent(percent);
  const key = actionKey(printer, fanActionKey(fanKey, normalizedPercent));
  setActionLoading(key, true);
  try {
    const data = await postFormJson(`/api/printers/${printer.serial}/fan`, { fan: fanKey, percent: normalizedPercent });
    recordResult(`${printerDisplayName(printer)} 风扇 ${fanKey} ${normalizedPercent}%`, data);
    ElMessage.success("风扇命令已下发");
    applyLocalFanFeedback(printer, fanKey, normalizedPercent);
    await syncPrinterAfterAction(printer, `风扇 ${normalizedPercent}%`, { delayMs: 900, statusSource: commandStatusSource(printer, data) });
    return true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "风扇设置失败");
    return false;
  } finally {
    setActionLoading(key, false);
  }
}

async function setPrinterSpeed(printer: DashboardPrinter, level: number) {
  const key = actionKey(printer, `speed-${level}`);
  setActionLoading(key, true);
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/speed/${level}`, { method: "POST" });
    recordResult(`${printerDisplayName(printer)} 速度 ${level}`, data);
    ElMessage.success("速度已切换");
    applyLocalSpeedFeedback(printer, level);
    await syncPrinterAfterAction(printer, `速度 ${level}`);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "速度切换失败");
  } finally {
    setActionLoading(key, false);
  }
}

function openTemperatureDialog(printer: DashboardPrinter) {
  activePrinter.value = printer;
  const nextForm = {
    nozzle_temp: printer.temperature?.nozzle_target == null ? "" : String(printer.temperature.nozzle_target),
    bed_temp: printer.temperature?.bed_target == null ? "" : String(printer.temperature.bed_target)
  };
  temperatureForm.value = nextForm;
  temperatureOriginal.value = { ...nextForm };
  temperatureDialogVisible.value = true;
}

async function submitTemperature() {
  if (!activePrinter.value) return;
  const printer = activePrinter.value;
  const changed = changedTemperatureFields();
  if (!changed.nozzle_temp && !changed.bed_temp) {
    ElMessage.info("温度没有变化，不需要发送命令");
    return;
  }
  const key = actionKey(printer, "temperature");
  setActionLoading(key, true);
  try {
    const data = await postFormJson(`/api/printers/${printer.serial}/temperature`, changed);
    recordResult(`${printerDisplayName(printer)} 温度设置`, data);
    ElMessage.success("温度命令已确认");
    applyLocalTemperatureFeedback(printer);
    temperatureOriginal.value = { ...temperatureForm.value };
    temperatureDialogVisible.value = false;
    await syncPrinterAfterAction(printer, "温度设置", { delayMs: 500 });
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "温度设置失败");
  } finally {
    setActionLoading(key, false);
  }
}

function setRoomTemperature() {
  temperatureForm.value = { nozzle_temp: "0", bed_temp: "0" };
}

function refreshSnapshot(serial: string, options: { after?: number } = {}) {
  const url = new URL(`/api/printers/${serial}/snapshot`, window.location.origin);
  if (options.after) url.searchParams.set("after", String(options.after));
  url.searchParams.set("t", String(Date.now()));
  const nextSrc = `${url.pathname}${url.search}`;
  const seq = (snapshotRequestSeq[serial] || 0) + 1;
  snapshotRequestSeq[serial] = seq;
  const image = new Image();
  image.onload = async () => {
    try {
      await image.decode?.();
    } catch {
      // decode() may reject for already-decoded or unsupported formats; onload is enough to keep the old frame until swap.
    }
    if (snapshotRequestSeq[serial] !== seq) return;
    snapshotUrls.value = { ...snapshotUrls.value, [serial]: nextSrc };
  };
  image.src = nextSrc;
}

function cloudCameraEligible(printer: DashboardPrinter) {
  return Boolean(printer.online && !printerSnapshotEnabled(printer) && printer.connection?.source === "cloud");
}

function queueCloudSnapshot(printer: DashboardPrinter) {
  const serial = printer.serial;
  if (!cloudCameraAutoRefreshEnabled.value || !cloudCameraEligible(printer)) return;
  if (cloudSnapshotQueued.has(serial) || cloudSnapshotInFlight.has(serial)) return;
  cloudSnapshotQueued.add(serial);
  cloudSnapshotQueue.push(serial);
  cloudSnapshotStates.value = { ...cloudSnapshotStates.value, [serial]: cloudSnapshotUrls.value[serial] ? "playing" : "connecting" };
  pumpCloudSnapshotQueue();
}

function queueVisibleCloudSnapshots() {
  if (!cloudCameraAutoRefreshEnabled.value || activeView.value !== "dashboard") return;
  const visible = visibleDashboardSerials.size
    ? filteredDashboardPrinters.value.filter((printer) => visibleDashboardSerials.has(printer.serial))
    : filteredDashboardPrinters.value.slice(0, 3);
  visible.forEach(queueCloudSnapshot);
}

function pumpCloudSnapshotQueue() {
  while (cloudSnapshotActiveRequests < 2 && cloudSnapshotQueue.length) {
    const serial = cloudSnapshotQueue.shift();
    if (!serial) break;
    cloudSnapshotQueued.delete(serial);
    const printer = printers.value.find((item) => item.serial === serial);
    if (!printer || !cloudCameraAutoRefreshEnabled.value || !cloudCameraEligible(printer)) continue;

    cloudSnapshotActiveRequests += 1;
    cloudSnapshotInFlight.add(serial);
    const generation = cloudSnapshotGeneration;
    const requestStartedAt = Date.now();
    const seq = (cloudSnapshotRequestSeq[serial] || 0) + 1;
    cloudSnapshotRequestSeq[serial] = seq;
    const controller = new AbortController();
    cloudSnapshotControllers.set(serial, controller);
    const url = new URL(`/api/cloud/printers/${serial}/camera-frame.jpg`, window.location.origin);
    url.searchParams.set("t", String(requestStartedAt));

    void (async () => {
      let objectUrl = "";
      try {
        const response = await fetch(`${url.pathname}${url.search}`, {
          cache: "no-store",
          credentials: "same-origin",
          signal: controller.signal
        });
        if (!response.ok) throw new Error(`云画面请求失败（HTTP ${response.status}）`);
        const blob = await response.blob();
        if (!blob.type.startsWith("image/")) throw new Error("云画面返回了非图片内容");
        objectUrl = URL.createObjectURL(blob);
        const image = new Image();
        await new Promise<void>((resolve, reject) => {
          image.onload = () => resolve();
          image.onerror = () => reject(new Error("云画面图片解码失败"));
          image.src = objectUrl;
        });

        if (generation !== cloudSnapshotGeneration || cloudSnapshotRequestSeq[serial] !== seq) {
          URL.revokeObjectURL(objectUrl);
          return;
        }
        const previousUrl = cloudSnapshotUrls.value[serial] || "";
        cloudSnapshotUrls.value = { ...cloudSnapshotUrls.value, [serial]: objectUrl };
        cloudSnapshotStates.value = { ...cloudSnapshotStates.value, [serial]: "playing" };
        delete cloudSnapshotFailureStartedAt[serial];
        if (previousUrl.startsWith("blob:") && previousUrl !== objectUrl) URL.revokeObjectURL(previousUrl);
        objectUrl = "";
      } catch (error) {
        if (objectUrl) URL.revokeObjectURL(objectUrl);
        if (controller.signal.aborted || generation !== cloudSnapshotGeneration || cloudSnapshotRequestSeq[serial] !== seq) return;
        const failureStartedAt = cloudSnapshotFailureStartedAt[serial] || requestStartedAt;
        cloudSnapshotFailureStartedAt[serial] = failureStartedAt;
        const timedOut = Date.now() - failureStartedAt >= 75_000;
        const hasPreviousFrame = Boolean(cloudSnapshotUrls.value[serial]);
        cloudSnapshotStates.value = {
          ...cloudSnapshotStates.value,
          [serial]: timedOut ? "failed" : hasPreviousFrame ? "reconnecting" : "connecting"
        };
      } finally {
        if (generation !== cloudSnapshotGeneration) return;
        if (cloudSnapshotControllers.get(serial) === controller) cloudSnapshotControllers.delete(serial);
        cloudSnapshotActiveRequests = Math.max(0, cloudSnapshotActiveRequests - 1);
        cloudSnapshotInFlight.delete(serial);
        pumpCloudSnapshotQueue();
      }
    })();
  }
}

function setupCloudCameraObserver() {
  nextTick(() => {
    cloudCameraObserver?.disconnect();
    visibleDashboardSerials.clear();
    visibleOverviewCameraSerials.clear();
    overviewCameraVisibilityVersion.value += 1;
    if (!("IntersectionObserver" in window)) {
      filteredDashboardPrinters.value.slice(0, 3).forEach((printer) => {
        visibleDashboardSerials.add(printer.serial);
        visibleOverviewCameraSerials.add(printer.serial);
      });
      queueVisibleCloudSnapshots();
      return;
    }
    cloudCameraObserver = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          const element = entry.target as HTMLElement;
          const serial = element.dataset.printerSerial || "";
          if (!serial) return;
          const isOverviewCard = element.classList.contains("overview-printer-card");
          if (isOverviewCard) {
            if (entry.isIntersecting) visibleOverviewCameraSerials.add(serial);
            else visibleOverviewCameraSerials.delete(serial);
            overviewCameraVisibilityVersion.value += 1;
            return;
          }
          if (entry.isIntersecting) {
            visibleDashboardSerials.add(serial);
            const printer = printers.value.find((item) => item.serial === serial);
            if (printer) queueCloudSnapshot(printer);
          } else {
            visibleDashboardSerials.delete(serial);
          }
        });
      },
      { rootMargin: "160px 0px", threshold: 0.05 }
    );
    document.querySelectorAll<HTMLElement>(".printer-list-item[data-printer-serial], .overview-printer-card[data-printer-serial]").forEach((element) => cloudCameraObserver?.observe(element));
  });
}

function refreshSnapshotAfterAction(serial: string) {
  [0, 700, 1600].forEach((delay) => {
    window.setTimeout(() => refreshSnapshot(serial), delay);
  });
}

function snapshotUrl(printer: DashboardPrinter) {
  if (printerSnapshotEnabled(printer)) {
    return snapshotUrls.value[printer.serial] || `/api/printers/${printer.serial}/snapshot`;
  }
  return cloudSnapshotUrls.value[printer.serial] || "";
}

function cloudSnapshotStatusText(printer: DashboardPrinter) {
  if (!cloudCameraAutoRefreshEnabled.value) return "云画面自动刷新已关闭";
  const state = cloudSnapshotStates.value[printer.serial] || "idle";
  if (state === "connecting") return "云摄像头连接中";
  if (state === "reconnecting") return "云画面重连中，保留上一帧";
  if (state === "failed") return "云画面连接超时，正在重试";
  if (state === "playing") return "云画面";
  return "等待云画面";
}

function printerModelImage(printer: DashboardPrinter) {
  const url = new URL(`/api/printers/${printer.serial}/model-image`, window.location.origin);
  const marker = printer.job?.file || printer.job?.name || "";
  if (marker) url.searchParams.set("job", marker);
  return `${url.pathname}${url.search}`;
}

function jobCloudThumbnail(printer: DashboardPrinter) {
  const raw = String(printer.job?.thumbnail_url || "").trim();
  if (!raw) return "";
  if (raw.startsWith("/")) return raw;
  try {
    const url = new URL(raw);
    return ["http:", "https:", "data:"].includes(url.protocol) ? raw : "";
  } catch {
    return "";
  }
}

function printerJobThumbnail(printer: DashboardPrinter) {
  const cloudThumbnail = jobCloudThumbnail(printer);
  if (cloudThumbnail) return cloudThumbnail;
  const versionId = Number(printer.job?.model_library?.version_id || 0);
  if (versionId > 0) return `/api/model-versions/${versionId}/thumbnail`;
  return printerModelImage(printer);
}

function openVideo(printer: DashboardPrinter) {
  if (!printerLiveVideoAvailable(printer)) {
    ElMessage.warning("当前摄像头暂不可用");
    return;
  }
  activePrinter.value = printer;
  videoOpenedAt.value = Date.now() / 1000;
  videoDialogVisible.value = true;
}

function setFrameInterpolationEnabled(value: boolean) {
  frameInterpolationEnabled.value = value;
  try {
    window.localStorage.setItem(CAMERA_INTERPOLATION_KEY, value ? "1" : "0");
  } catch {
    // Keep the runtime choice when browser storage is unavailable.
  }
}

function closeVideoDialog() {
  if (activePrinter.value) {
    if (printerSnapshotEnabled(activePrinter.value)) {
      refreshSnapshot(activePrinter.value.serial, { after: videoOpenedAt.value });
    } else {
      queueCloudSnapshot(activePrinter.value);
    }
  }
  videoDialogVisible.value = false;
}

function normalizedPrinterModel(printer: DashboardPrinter) {
  return String(printer.model || "").trim().toUpperCase().replace(/[\s-]/g, "");
}

function axisControlDisabledReason(printer: DashboardPrinter) {
  if (!["P1S", "C12", "BAMBULABP1S", "BBLP1S"].includes(normalizedPrinterModel(printer))) return "当前控制面板仅支持 P1S";
  if (!printer.online) return "打印机离线，不能移动轴";
  const statusText = [printer.job?.status?.state, printer.job?.status?.label, printer.print_status].filter(Boolean).join(" ").toLowerCase();
  if (printer.job?.active || /running|printing|prepare|打印中/.test(statusText)) return "打印任务进行中，不能移动轴";
  if (/pause|paused|暂停/.test(statusText)) return "打印任务暂停中，不能移动轴";
  return "";
}

function openAxisControl(printer: DashboardPrinter) {
  const reason = axisControlDisabledReason(printer);
  if (reason) {
    ElMessage.warning(reason);
    return;
  }
  axisPrinter.value = printer;
  videoOpenedAt.value = Date.now() / 1000;
  axisDialogVisible.value = true;
}

function closeAxisDialog() {
  if (axisPrinter.value) {
    if (printerSnapshotEnabled(axisPrinter.value)) {
      refreshSnapshot(axisPrinter.value.serial, { after: videoOpenedAt.value });
    } else {
      queueCloudSnapshot(axisPrinter.value);
    }
  }
  axisCommandLoading.value = "";
  axisDialogVisible.value = false;
}

async function runAxisCommand(
  axis: "X" | "Y" | "Z",
  commandDistance: -10 | -1 | 1 | 10,
  displayDistance: -10 | -1 | 1 | 10 = commandDistance
) {
  const printer = axisPrinter.value;
  if (!printer || axisCommandLoading.value) return;
  axisCommandLoading.value = `${axis}:${commandDistance}`;
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/axis-control`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ axis, distance: commandDistance })
    });
    recordResult(`${printerDisplayName(printer)} ${axis}轴 ${displayDistance > 0 ? "+" : ""}${displayDistance}mm`, data);
    ElMessage.success(`${axis} 轴已移动 ${displayDistance > 0 ? "+" : ""}${displayDistance}mm`);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "轴移动失败");
  } finally {
    axisCommandLoading.value = "";
  }
}

async function homePrinterAxes() {
  const printer = axisPrinter.value;
  if (!printer || axisCommandLoading.value) return;
  try {
    await ElMessageBox.confirm("归位会移动工具头与热床，请确认打印机内部没有障碍物。", "确认一键归位", {
      type: "warning",
      confirmButtonText: "确认归位",
      cancelButtonText: "取消"
    });
  } catch {
    return;
  }
  axisCommandLoading.value = "HOME";
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/axis-control`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ axis: "HOME", distance: 0 })
    });
    recordResult(`${printerDisplayName(printer)} 一键归位`, data);
    ElMessage.success("归位命令已下发");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "归位失败");
  } finally {
    axisCommandLoading.value = "";
  }
}

function printerSnapshotEnabled(printer: DashboardPrinter) {
  return Boolean(printer.online && printer.snapshot_enabled && printer.local_mqtt_enabled);
}

function printerAiAnalysisEnabled(printer: DashboardPrinter) {
  return Boolean(printer.online && printer.job?.active && printerLiveVideoAvailable(printer));
}

function printerLiveVideoAvailable(printer: DashboardPrinter) {
  return printerSnapshotEnabled(printer) || cloudCameraEligible(printer);
}

function printerLiveStreamUrl(printer: DashboardPrinter) {
  return printerSnapshotEnabled(printer)
    ? `/api/printers/${printer.serial}/stream.mjpeg`
    : `/api/cloud/printers/${printer.serial}/camera-stream.mjpeg`;
}

function printerStatusLabel(printer: DashboardPrinter) {
  const state = String(printer.job?.status?.state || "").toLowerCase();
  if (state === "error" && printer.hms?.active) return "打印失败 · HMS 告警";
  if (state === "error") return "打印失败";
  if (printer.hms?.active) return "设备异常";
  return printer.job?.status?.label || printer.print_status || (printer.online ? "待同步" : "离线");
}

function printerStatusKind(printer: DashboardPrinter) {
  const text = [printer.job?.status?.state, printer.job?.status?.label, printer.print_status, printer.hms?.print_error, printer.hms?.msg]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  if (!printer.online) return "offline";
  if (printer.hms?.active || /fail|error|failed|abort|异常|失败|错误/.test(text)) return "error";
  if (/pause|paused|暂停/.test(text)) return "paused";
  if (/idle|ready|finish|空闲|完成|未打印/.test(text)) return "idle";
  if (printer.job?.active || /print|run|running|printing|prepare|打印中|打印/.test(text)) return "printing";
  if (!printer.job?.active) return "idle";
  return "unknown";
}

function offlineReason(printer: DashboardPrinter) {
  return printer.offline?.error || (printer.online ? "" : "等待打印机状态超时");
}

function normalizeSerialValue(serial?: string | null) {
  return String(serial || "").trim().toUpperCase();
}

function isSerialRevealed(serial?: string | null) {
  const value = normalizeSerialValue(serial);
  return Boolean(value && revealedSerials.value[value]);
}

function displaySerial(serial?: string | null) {
  const value = normalizeSerialValue(serial);
  if (!value) return "";
  if (isSerialRevealed(value)) return value;
  if (value.length <= 7) {
    return `${value.slice(0, 3)}${"*".repeat(Math.max(1, value.length - 3))}`;
  }
  return `${value.slice(0, 3)}${"*".repeat(Math.max(4, value.length - 7))}${value.slice(-4)}`;
}

function toggleSerialReveal(serial?: string | null) {
  const value = normalizeSerialValue(serial);
  if (!value) return;
  revealedSerials.value = { ...revealedSerials.value, [value]: !revealedSerials.value[value] };
}

function serialToggleTitle(serial?: string | null) {
  return isSerialRevealed(serial) ? "点击隐藏序列号" : "点击显示完整序列号";
}

function printerDisplayName(printer?: { name?: string; serial?: string } | null) {
  return printer?.name || displaySerial(printer?.serial) || "未知机器";
}

function printerNameOnlyForSerial(serial?: string) {
  return printers.value.find((printer) => printer.serial === serial)?.name || "";
}

function printerNameForSerial(serial?: string) {
  return printerNameOnlyForSerial(serial) || displaySerial(serial) || "未知机器";
}

function cameraFrameTime(value?: number) {
  const timestamp = Number(value || 0);
  if (!timestamp) return "暂无帧";
  return new Date(timestamp * 1000).toLocaleString("zh-CN", { hour12: false });
}

function trayTooltip(tray?: Tray | null) {
  if (!tray) return "";
  const temp =
    tray.temp_min || tray.temp_max
      ? `温度 ${tray.temp_min || "-"}-${tray.temp_max || "-"}°C`
      : "";
  return [tray.type, tray.name, tray.sub_brand, tray.detail, colorDisplayText(tray), temp].filter(Boolean).join(" · ");
}

function trayHasMaterial(tray?: Tray | null) {
  if (!tray) return false;
  const text = [tray.type, tray.name, tray.sub_brand, tray.detail].filter(Boolean).join(" ").toLowerCase();
  return Boolean(tray.installed || tray.known_material || (text && !text.includes("空槽") && !text.includes("empty")));
}

type ColorTextItem = { color_text?: string; color_label?: string; color?: string };

function normalizeColorCode(value?: string | null) {
  return String(value || "")
    .trim()
    .replace(/^#/, "")
    .toUpperCase()
    .replace(/[^0-9A-F]/g, "");
}

function colorDisplayText(item?: ColorTextItem | null) {
  if (!item) return "";
  return String(item.color_label || item.color_text || "").trim();
}

function colorCodeButtonStyle(item?: ColorTextItem | null) {
  return { "--color-code-accent": displayColor(item?.color, "#94a3b8") };
}

function colorCodeButtonClass(item?: ColorTextItem | null) {
  const label = String(item?.color_label || "").trim();
  if (!label) return "rgb-code";
  const normalized = label.toLowerCase();
  return label.includes("白") || normalized.includes("white") ? "mapped-white" : "mapped-color";
}

function trayDisplayText(tray?: Tray | null) {
  if (!tray) return "未命名";
  return tray.name || tray.sub_brand || tray.detail || colorDisplayText(tray) || "未命名";
}

function trayDisplayUsesColor(tray?: Tray | null) {
  return Boolean(tray?.color_text && !tray.name && !tray.sub_brand && !tray.detail);
}

function amsOptionMaterialText(option?: AmsOption | null) {
  return [option?.type, option?.name].filter(Boolean).join(" · ");
}

function openColorMappingDialog(item?: ColorTextItem | null) {
  const rgbCode = normalizeColorCode(item?.color_text);
  if (!rgbCode) return;
  colorMappingForm.value = { rgb_code: rgbCode, label: String(item?.color_label || "").trim() };
  colorMappingDialogVisible.value = true;
}

function applyColorMappingToItem(item: ColorTextItem | null | undefined, rgbCode: string, label: string) {
  if (!item || normalizeColorCode(item.color_text) !== rgbCode) return;
  item.color_label = label;
}

function applyColorMappingLocally(rgbCode: string, label: string) {
  printers.value.forEach((printer) => {
    (printer.ams_units || []).forEach((ams) => {
      (ams.trays || []).forEach((tray) => applyColorMappingToItem(tray, rgbCode, label));
    });
    applyColorMappingToItem(printer.external_spool, rgbCode, label);
    (printer.storage_context?.ams_options || []).forEach((option) => applyColorMappingToItem(option, rgbCode, label));
  });
  Object.values(storagePanels.value).forEach((state) => {
    (state.ams_options || []).forEach((option) => applyColorMappingToItem(option, rgbCode, label));
  });
  (batchData.value?.printers || []).forEach((item) => {
    (item.ams_options || []).forEach((option) => applyColorMappingToItem(option, rgbCode, label));
  });
}

async function saveColorMapping() {
  const rgbCode = normalizeColorCode(colorMappingForm.value.rgb_code);
  if (!rgbCode) {
    ElMessage.warning("颜色编码不能为空");
    return;
  }
  colorMappingSaving.value = true;
  try {
    const label = colorMappingForm.value.label.trim();
    const data = await fetchJson<{ mapping?: { rgb_code?: string; label?: string } }>("/api/filament-color-mappings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ rgb_code: rgbCode, label })
    });
    recordResult("保存耗材颜色映射", data);
    applyColorMappingLocally(rgbCode, label);
    colorMappingDialogVisible.value = false;
    ElMessage.success(label ? "颜色映射已保存" : "颜色映射已清除");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存颜色映射失败");
  } finally {
    colorMappingSaving.value = false;
  }
}

function hmsMessageTitle(item: HmsItem) {
  const message = item.message;
  return typeof message === "string" ? message : message?.title || "未知 HMS 异常";
}

function hmsMessageDescription(item: HmsItem) {
  const message = item.message;
  return typeof message === "string" ? "" : message?.description || "";
}

function hmsChineseNote(item: HmsItem) {
  return [hmsMessageTitle(item), hmsMessageDescription(item)].filter(Boolean).join("：");
}

function hmsMessageKnown(item: HmsItem) {
  const message = item.message;
  return typeof message === "string" ? Boolean(message && message !== "未知 HMS 异常") : message?.known === true;
}

function hmsMessageSourceLabel(item: HmsItem) {
  const message = item.message;
  if (typeof message !== "string" && message?.source === "local") return "本地维护";
  return hmsMessageKnown(item) ? "已维护" : "未维护";
}

function openHmsMappingDialog(item: HmsItem) {
  const hmsCode = String(item.hms_code || "").trim();
  if (!hmsCode) {
    ElMessage.warning("缺少 HMS 错误代码");
    return;
  }
  hmsMappingForm.value = {
    hms_code: hmsCode,
    title: hmsMessageKnown(item) ? hmsMessageTitle(item) : "",
    description: hmsMessageKnown(item) ? hmsMessageDescription(item) : "",
    suggestion: typeof item.message === "string" ? "" : item.message?.suggestion || ""
  };
  hmsMappingDialogVisible.value = true;
}

function applyHmsMappingLocally(hmsCode: string, mapping: { title?: string; description?: string; suggestion?: string }) {
  const normalized = hmsCode.trim().toUpperCase().replace(/[\s-]+/g, "_");
  printers.value.forEach((printer) => {
    (printer.hms?.items || []).forEach((item) => {
      const itemCode = String(item.hms_code || "").trim().toUpperCase().replace(/[\s-]+/g, "_");
      if (itemCode !== normalized) return;
      if (mapping.title?.trim()) {
        item.message = { known: true, source: "local", title: mapping.title.trim(), description: mapping.description?.trim() || "", suggestion: mapping.suggestion?.trim() || "" };
      } else {
        item.message = { known: false, source: "unknown", title: "未知 HMS 异常", description: "本地中文映射表中还没有这个 HMS 码。", suggestion: "保留 HMS 码和原始 attr/code，便于核对后补充。" };
      }
    });
  });
}

async function saveHmsMapping() {
  const hmsCode = hmsMappingForm.value.hms_code.trim();
  if (!hmsCode) {
    ElMessage.warning("HMS 错误代码不能为空");
    return;
  }
  hmsMappingSaving.value = true;
  try {
    const payload = {
      hms_code: hmsCode,
      title: hmsMappingForm.value.title.trim(),
      description: hmsMappingForm.value.description.trim(),
      suggestion: hmsMappingForm.value.suggestion.trim()
    };
    const data = await fetchJson<{ mapping?: { hms_code?: string; title?: string; description?: string; suggestion?: string } }>("/api/hms-message-mappings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
    recordResult("保存 HMS 中文映射", data);
    applyHmsMappingLocally(data.mapping?.hms_code || hmsCode, payload);
    hmsMappingDialogVisible.value = false;
    ElMessage.success(payload.title ? "HMS 说明已保存" : "HMS 说明已清除");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存 HMS 说明失败");
  } finally {
    hmsMappingSaving.value = false;
  }
}

function pauseCommand(printer: DashboardPrinter) {
  return printer.job?.status?.state === "paused" ? "resume" : "pause";
}

function pauseLabel(printer: DashboardPrinter) {
  return printer.job?.status?.state === "paused" ? "继续" : "暂停";
}

function pauseDisabled(printer: DashboardPrinter) {
  const state = printer.job?.status?.state || "";
  return !["running", "paused"].includes(state);
}

function stopDisabled(printer: DashboardPrinter) {
  const state = printer.job?.status?.state || "";
  return !["running", "paused"].includes(state);
}

async function loadModels() {
  loadingModels.value = true;
  try {
    const url = new URL("/api/models", window.location.origin);
    if (modelQuery.value.trim()) {
      url.searchParams.set("query", modelQuery.value.trim());
    }
    selectedGroups.value.forEach((group) => url.searchParams.append("groups", group));
    selectedTags.value.forEach((tag) => url.searchParams.append("tags", tag));
    const data = await fetchJson<{
      models: ModelItem[];
      groups: FilterOption[];
      tags: FilterOption[];
      collections: ModelCollection[];
    }>(url.toString());
    models.value = data.models || [];
    groups.value = data.groups || [];
    tags.value = data.tags || [];
    modelCollections.value = data.collections || [];
    if (activeCollectionId.value && !modelCollections.value.some((item) => Number(item.id) === Number(activeCollectionId.value))) {
      activeCollectionId.value = null;
    }
    const maxPage = Math.max(1, Math.ceil(models.value.length / modelPageSize.value));
    if (modelPage.value > maxPage) {
      modelPage.value = maxPage;
    }
    const visibleIds = new Set(models.value.map((model) => Number(model.id)));
    selectedModelIds.value = Object.fromEntries(
      Object.entries(selectedModelIds.value)
        .map(([id, selected]) => [Number(id), selected] as const)
        .filter(([id, selected]) => selected && visibleIds.has(id))
    );
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取模型库失败");
  } finally {
    loadingModels.value = false;
  }
}

function collectionName(collectionId?: number | null) {
  return modelCollections.value.find((collection) => Number(collection.id) === Number(collectionId))?.name || "";
}

function enterCollection(collection: ModelCollection) {
  if (modelExportMode.value) return;
  activeCollectionId.value = Number(collection.id);
  modelPage.value = 1;
}

function leaveCollection() {
  activeCollectionId.value = null;
  modelPage.value = 1;
}

function openCreateModelDialog() {
  createForm.value.collection_id = activeCollectionId.value;
  createDialogVisible.value = true;
}

function openCollectionDialog(collection?: ModelCollection) {
  editingCollection.value = collection || null;
  collectionForm.value = {
    name: collection?.name || "",
    description: collection?.description || ""
  };
  collectionDialogVisible.value = true;
}

async function saveCollection() {
  const name = collectionForm.value.name.trim();
  if (!name) {
    ElMessage.warning("请填写合集名称");
    return;
  }
  collectionSaving.value = true;
  try {
    const editing = editingCollection.value;
    await fetchJson(editing ? `/api/model-collections/${editing.id}` : "/api/model-collections", {
      method: editing ? "PATCH" : "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name, description: collectionForm.value.description.trim() })
    });
    collectionDialogVisible.value = false;
    ElMessage.success(editing ? "合集信息已保存" : "合集已创建");
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存合集失败");
  } finally {
    collectionSaving.value = false;
  }
}

function openDeleteCollectionDialog(collection: ModelCollection) {
  editingCollection.value = collection;
  deleteCollectionMode.value = "keep";
  deleteCollectionDialogVisible.value = true;
}

function handleCollectionCommand(command: string, collection: ModelCollection) {
  if (command === "edit") openCollectionDialog(collection);
  if (command === "delete") openDeleteCollectionDialog(collection);
}

async function confirmDeleteCollection() {
  const collection = editingCollection.value;
  if (!collection) return;
  deletingCollection.value = true;
  try {
    const cascade = deleteCollectionMode.value === "cascade";
    await fetchJson(`/api/model-collections/${collection.id}?delete_models=${cascade ? "true" : "false"}`, { method: "DELETE" });
    if (Number(activeCollectionId.value) === Number(collection.id)) activeCollectionId.value = null;
    deleteCollectionDialogVisible.value = false;
    ElMessage.success(cascade ? `合集及其中 ${Number(collection.model_count || 0)} 个模型已删除` : "合集已删除，模型已移至全部模型");
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "删除合集失败");
  } finally {
    deletingCollection.value = false;
  }
}

function handleModelDragStart(event: DragEvent, model: ModelItem) {
  if (modelExportMode.value) {
    event.preventDefault();
    return;
  }
  draggedModelId.value = Number(model.id);
  event.dataTransfer?.setData("text/plain", String(model.id));
  if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
}

function handleModelDragEnd() {
  draggedModelId.value = null;
  collectionDropTargetId.value = null;
}

async function moveDraggedModel(collection: ModelCollection) {
  const modelId = draggedModelId.value;
  collectionDropTargetId.value = null;
  draggedModelId.value = null;
  if (!modelId) return;
  const model = models.value.find((item) => Number(item.id) === modelId);
  if (Number(model?.collection_id) === Number(collection.id)) return;
  try {
    await fetchJson(`/api/models/${modelId}/collection`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ collection_id: collection.id })
    });
    ElMessage.success(`已移动到合集「${collection.name}」`);
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "移动模型失败");
  }
}

function closeModelContextMenu() {
  if (!modelContextMenu.value.visible) return;
  modelContextMenu.value = { visible: false, x: 0, y: 0, model: null };
}

function openModelContextMenu(event: MouseEvent, model: ModelItem) {
  if (modelExportMode.value || (!modelCollections.value.length && !model.collection_id)) return;
  const menuWidth = 246;
  const menuHeight = model.collection_id ? 160 : 92;
  modelContextMenu.value = {
    visible: true,
    x: Math.max(10, Math.min(event.clientX, window.innerWidth - menuWidth - 10)),
    y: Math.max(10, Math.min(event.clientY, window.innerHeight - menuHeight - 10)),
    model
  };
}

function handleModelContextMenuKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    closeModelContextMenu();
    closeSlicerInstanceContextMenu();
  }
}

async function removeModelFromCurrentCollection() {
  const model = modelContextMenu.value.model;
  const collection = activeCollection.value;
  if (!model || !collection || removingModelFromCollectionId.value) return;
  const modelId = Number(model.id);
  closeModelContextMenu();
  removingModelFromCollectionId.value = modelId;
  try {
    await fetchJson(`/api/models/${modelId}/collection`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ collection_id: null })
    });
    models.value = models.value.map((item) => (Number(item.id) === modelId ? { ...item, collection_id: null } : item));
    ElMessage.success(`「${model.name || "模型"}」已移出合集「${collection.name}」`);
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "移出合集失败");
  } finally {
    removingModelFromCollectionId.value = null;
  }
}

function openMoveModelToCollectionDialog() {
  const model = modelContextMenu.value.model;
  if (!model) return;
  closeModelContextMenu();
  moveToCollectionModel.value = model;
  moveToCollectionId.value = Number(model.collection_id || 0) || null;
  moveToCollectionDialogVisible.value = true;
}

function closeMoveToCollectionDialog() {
  if (movingModelToCollection.value) return;
  moveToCollectionDialogVisible.value = false;
  moveToCollectionModel.value = null;
  moveToCollectionId.value = null;
}

async function confirmMoveModelToCollection() {
  const model = moveToCollectionModel.value;
  const collectionId = moveToCollectionId.value;
  if (!model || !collectionId || movingModelToCollection.value) return;
  const modelId = Number(model.id);
  if (Number(model.collection_id) === Number(collectionId)) {
    moveToCollectionDialogVisible.value = false;
    return;
  }
  const collection = modelCollections.value.find((item) => Number(item.id) === Number(collectionId));
  movingModelToCollection.value = true;
  try {
    await fetchJson(`/api/models/${modelId}/collection`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ collection_id: collectionId })
    });
    models.value = models.value.map((item) => (Number(item.id) === modelId ? { ...item, collection_id: collectionId } : item));
    moveToCollectionDialogVisible.value = false;
    moveToCollectionModel.value = null;
    moveToCollectionId.value = null;
    ElMessage.success(`「${model.name || "模型"}」已移动到合集「${collection?.name || "目标合集"}」`);
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "移动到合集失败");
  } finally {
    movingModelToCollection.value = false;
  }
}

function jobStartedLabel(printer: DashboardPrinter) {
  const raw = String(printer.job?.started_at || "").trim();
  if (!raw) return "";
  const parsed = new Date(raw);
  if (!Number.isFinite(parsed.getTime())) return "";
  const parts = new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false
  }).formatToParts(parsed);
  const value = (type: string) => parts.find((part) => part.type === type)?.value || "";
  return `发起 ${value("month")}-${value("day")} ${value("hour")}:${value("minute")}`;
}

function jobStartedTitle(printer: DashboardPrinter) {
  const raw = String(printer.job?.started_at || "").trim();
  if (!raw) return "";
  const parsed = new Date(raw);
  const source = printer.job?.started_at_source === "mqtt" ? "MQTT" : "拓竹云 API";
  return Number.isFinite(parsed.getTime()) ? `打印发起时间：${parsed.toLocaleString("zh-CN")} · 来源：${source}` : "";
}

function resetModelFilters() {
  modelQuery.value = "";
  selectedGroups.value = [];
  selectedTags.value = [];
  modelPage.value = 1;
  loadModels();
}

function toggleModelSelected(modelId: number) {
  selectedModelIds.value = { ...selectedModelIds.value, [modelId]: !selectedModelIds.value[modelId] };
}

function handleModelCardClick(model: ModelItem) {
  if (modelExportMode.value) {
    toggleModelSelected(Number(model.id));
    return;
  }
  openModelDetail(model.id);
}

function setModelExportMode(value: boolean) {
  modelExportMode.value = value;
  if (!value) {
    selectedModelIds.value = {};
  }
}

function toggleVisibleModelSelection() {
  const visibleIds = pagedModels.value.map((model) => Number(model.id));
  if (!visibleIds.length) return;
  const allSelected = visibleIds.every((id) => selectedModelIds.value[id]);
  const next = { ...selectedModelIds.value };
  visibleIds.forEach((id) => {
    next[id] = !allSelected;
  });
  selectedModelIds.value = next;
}

function modelImportableVersionCount() {
  return Number(modelImportPreview.value?.summary?.importable_version_count || 0);
}

function responseDownloadFilename(response: Response, fallback: string) {
  const disposition = response.headers.get("Content-Disposition") || response.headers.get("content-disposition") || "";
  const utf8Match = disposition.match(/filename\*=UTF-8''([^;]+)/i);
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1]);
    } catch {
      // Fall back to the ASCII filename when a proxy rewrites the header.
    }
  }
  const match = disposition.match(/filename="?([^";]+)"?/i);
  return match?.[1] || fallback;
}

async function downloadResponse(response: Response, fallback: string) {
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = responseDownloadFilename(response, fallback);
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
  return link.download;
}

type ModelExportFormat = "bundle" | "3mf";

function showModelExportDoneDialog(count: number, allModels: boolean, format: ModelExportFormat) {
  const scopeLabel = allModels ? "全部模型" : "选中模型";
  const resultLabel = format === "3mf" ? "3MF 文件" : "模型包";
  void ElMessageBox.alert(
    `
      <section class="model-export-done-content">
        <div class="model-export-done-icon">✓</div>
        <div class="model-export-done-copy">
          <strong>${resultLabel}已生成</strong>
          <span>本次导出已完成，并已自动退出导出模式。</span>
        </div>
        <div class="model-export-done-stats">
          <span>范围 <b>${scopeLabel}</b></span>
          <span>数量 <b>${count}</b> 个模型</span>
        </div>
      </section>
    `,
    "模型导出完成",
    {
      confirmButtonText: "知道了",
      customClass: "model-export-done-box",
      dangerouslyUseHTMLString: true,
      type: "success"
    }
  );
}

function showModelImportCanceledDialog() {
  void ElMessageBox.alert("本次模型导入已取消，没有写入任何模型或版本。", "模型导入取消", {
    confirmButtonText: "知道了",
    type: "info"
  });
}

function showModelImportDoneDialog(data: { model_count?: number; version_count?: number; skipped_count?: number; warnings?: string[] }) {
  const warningText = data.warnings?.length ? `，另有 ${data.warnings.length} 条提示已记录到最近操作` : "";
  const skipText = data.skipped_count ? `，跳过重复 ${data.skipped_count} 个版本` : "";
  void ElMessageBox.alert(
    `本次已成功导入 ${data.model_count || 0} 个模型、${data.version_count || 0} 个版本${skipText}${warningText}。`,
    "模型导入完成",
    {
      confirmButtonText: "知道了",
      type: "success"
    }
  );
}

async function exportModels(modelIds: number[] = [], format: ModelExportFormat = "bundle") {
  exportingModels.value = true;
  const actionLabel = format === "3mf" ? "导出 3MF 文件" : "导出模型包";
  try {
    const response = await fetch("/api/models/export", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ model_ids: modelIds, format })
    });
    if (response.status === 401) {
      const data = await response.json().catch(() => ({}));
      redirectToSystemLogin(data?.login_url);
      return;
    }
    if (!response.ok) {
      const data = await response.json().catch(() => ({}));
      recordResult(`${actionLabel}失败`, data, false);
      throw new Error(apiErrorMessage(data, `${actionLabel}失败`));
    }
    const fallback = format === "3mf" ? `bambu_deck_3mf_${Date.now()}.zip` : `bambu_deck_models_${Date.now()}.zip`;
    const filename = await downloadResponse(response, fallback);
    recordResult(actionLabel, { ok: true, model_ids: modelIds, format, filename });
    const exportedCount = modelIds.length || models.value.length;
    setModelExportMode(false);
    showModelExportDoneDialog(exportedCount, !modelIds.length, format);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : `${actionLabel}失败`);
  } finally {
    exportingModels.value = false;
  }
}

function exportAllModels(format: ModelExportFormat) {
  void exportModels([], format);
}

function exportSelectedModels(format: ModelExportFormat) {
  if (!selectedModelIdList.value.length) {
    ElMessage.warning("请先选择要导出的模型");
    return;
  }
  void exportModels(selectedModelIdList.value, format);
}

function triggerModelImport() {
  modelImportInput.value?.click();
}

async function handleModelImportFile(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  if (!file.name.toLowerCase().endsWith(".zip")) {
    ElMessage.warning("请选择模型导出 zip 包");
    return;
  }
  modelImportFile.value = file;
  modelImportPreview.value = null;
  modelImportPreviewDialogVisible.value = true;
  modelImportPreviewLoading.value = true;
  try {
    const form = new FormData();
    form.append("bundle_file", file);
    const data = await fetchJson<{ preview?: ModelImportPreview }>("/api/models/import-preview", {
      method: "POST",
      body: form
    });
    recordResult("预览模型包导入", data);
    modelImportPreview.value = data.preview || null;
  } catch (error) {
    modelImportPreviewDialogVisible.value = false;
    modelImportFile.value = null;
    ElMessage.error(error instanceof Error ? error.message : "预览模型包失败");
  } finally {
    modelImportPreviewLoading.value = false;
  }
}

function closeModelImportPreview() {
  if (importingModels.value) return;
  const hadImportFile = Boolean(modelImportFile.value);
  modelImportPreviewDialogVisible.value = false;
  modelImportFile.value = null;
  modelImportPreview.value = null;
  if (hadImportFile) {
    showModelImportCanceledDialog();
  }
}

async function confirmModelImport() {
  const file = modelImportFile.value;
  if (!file) {
    ElMessage.warning("请先选择模型包");
    return;
  }
  if (!modelImportableVersionCount()) {
    ElMessage.warning("这个模型包没有可导入的新版本");
    return;
  }
  importingModels.value = true;
  try {
    const form = new FormData();
    form.append("bundle_file", file);
    const data = await fetchJson<{ model_count?: number; version_count?: number; skipped_count?: number; warnings?: string[] }>("/api/models/import", {
      method: "POST",
      body: form
    });
    recordResult("导入模型包", data);
    selectedModelIds.value = {};
    modelExportMode.value = false;
    modelImportPreviewDialogVisible.value = false;
    modelImportFile.value = null;
    modelImportPreview.value = null;
    await loadModels();
    showModelImportDoneDialog(data);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "导入模型包失败");
  } finally {
    importingModels.value = false;
  }
}

function importPreviewStatusType(item: ModelImportPreviewItem) {
  const status = item.status || "";
  if (status === "new" || status === "append") return "success";
  if (status === "duplicate") return "info";
  if (status === "warning") return "warning";
  return "primary";
}

function scheduleModelFilter() {
  if (modelFilterTimer) {
    window.clearTimeout(modelFilterTimer);
    modelFilterTimer = undefined;
  }
  modelFilterTimer = window.setTimeout(() => {
    if (activeView.value === "models") {
      loadModels();
    }
  }, 320);
}

function splitTags(value: string) {
  return value
    .split(/[,，\s]+/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function normalizeTags(value: string | string[]) {
  const raw = Array.isArray(value) ? value : splitTags(value);
  return Array.from(new Set(raw.map((item) => item.trim()).filter(Boolean)));
}

function isThreeMfFile(file?: File | null) {
  return Boolean(file?.name && file.name.toLowerCase().endsWith(".3mf"));
}

function currentPlate(version?:ModelVersion){const id=Number(version?.id);return plateLists.value[id]?.find(p=>p.index===plateChoice.value[id])}
function plateVersionData(version?:ModelVersion){return {...version,...currentPlate(version)}}
function plateSummary(version?:ModelVersion){const id=Number(version?.id);const list=plateLists.value[id];if(!list)return plateErrors.value[id]||'解析中…';if(!list.length)return '暂无打印盘';const n=list.filter(p=>p.plate_gcode).length;return (n?'已切片 '+n+'/'+list.length:'未切片 · '+list.length+' 盘')+' · 第 '+currentPlate(version)?.index+' 盘'}
async function loadPlates(version?:ModelVersion,refresh=false){
  const id=Number(version?.id);if(!id||plateLoading.has(id)||(!refresh&&plateLists.value[id]))return;
  plateLoading.add(id);delete plateErrors.value[id];
  try{const {plates}=await fetchJson<{plates:LibraryPlate[]}>('/api/model-versions/'+id+'/plates'+(refresh?'?refresh=1':''));
    plateLists.value[id]=plates;plateChoice.value[id]=(currentPlate(version)||plates.find(p=>p.printable)||plates[0])?.index||0;
  }catch(e){delete plateLists.value[id];plateErrors.value[id]=e instanceof Error?e.message:'解析失败'}finally{plateLoading.delete(id)}
}
function showPlates(version?:ModelVersion){if(!version?.id)return;plateVersion.value=version;plateMode.value='盘面预览';plateDialog.value=true;void loadPlates(version)}
function choosePlate(v:ModelVersion|undefined,p:LibraryPlate){if(!v?.id)return;plateChoice.value[v.id]=p.index;if((plateMode.value==='实时 3D'&&!p.has_mesh)||(plateMode.value==='切片路径'&&!p.plate_gcode))plateMode.value='盘面预览'}
function stepPlate(v:ModelVersion|undefined,step:number){if(!v?.id)return;const ps=plateLists.value[v.id];choosePlate(v,ps[(ps.findIndex(p=>p.index===plateChoice.value[v.id!])+step+ps.length)%ps.length])}
watch(()=>pagedModels.value.map(m=>m.latest_version),versions=>{for(const v of versions)void loadPlates(v)},{immediate:true});
watch(()=>activeModel.value?.versions,versions=>{for(const v of versions||[])void loadPlates(v)});
async function sliceFromLibrary(){
  const v=plateVersion.value,p=selectedPlate.value;if(!v?.id||!p?.has_mesh||slicerUploading.value)return;
  slicerUploading.value=true;
  try{
    const response=await fetch('/api/model-versions/'+v.id+'/source');if(!response.ok)throw Error('读取版本文件失败');
    const form=new FormData();form.append('model_file',await response.blob(),v.original_filename||'model.3mf');
    const source=await fetchJson<{source:{id:number}}>('/api/slicer/sources',{method:'POST',body:form});
    const created=await fetchJson<{draft:SlicerDraft;manifest:{plates:{id:string}[]}}>('/api/slicer/drafts',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({name:versionTitle(v)+' · 第 '+p.index+' 盘',source_ids:[source.source.id]})});
    plateDialog.value=false;detailDrawerVisible.value=false;selectView('slicer');await loadSlicerWorkspace();await openSlicerDraft(created.draft);
    if(activeSlicerDraft.value?.id===created.draft.id&&slicerPlates.value.some((x:any)=>x.id==='plate_'+p.index))selectSlicerPlate('plate_'+p.index);
    else ElMessage.warning('已创建草稿，未匹配原盘号，请检查摆盘');
  }catch(e){ElMessage.error(e instanceof Error?e.message:'创建草稿失败')}finally{slicerUploading.value=false}
}
function modelThumbnail(version?: ModelVersion) {
  const p=currentPlate(version);if(p)return p.thumbnail?'/api/model-versions/'+version!.id+'/thumbnail?plate='+p.index:'';
  return version?.id ? `/api/model-versions/${version.id}/thumbnail` : "";
}

function collectionPreviewThumbnail(collection: ModelCollection, index: number) {
  return modelThumbnail(collection.preview_models?.[index]?.latest_version);
}

function fileSizeLabel(value?: number) {
  const size = Number(value || 0);
  if (!size) return "未知大小";
  if (size < 1024 * 1024) return `${Math.round(size / 1024)} KB`;
  return `${(size / 1024 / 1024).toFixed(1)} MB`;
}

function versionTarget(version: ModelVersion) {
  const model = version.printer_model?.label || version.printer_model?.model || "未知机型";
  const nozzle = version.nozzle?.diameter ? `${version.nozzle.diameter}mm` : "未知喷嘴";
  return `${model} · ${nozzle} · ${bedTypeLabel(version.bed_type)}`;
}

function printTimeLabel(version?: ModelVersion | StorageFile) {
  const time = version?.print_time;
  if (!time?.known) return "";
  const total = time.total_label || durationLabel(time.total_seconds || 0);
  const model = time.model_label || durationLabel(time.model_seconds || 0);
  if (total && model && total !== model) return `总预估 ${total} · 模型 ${model}`;
  if (total) return `总预估 ${total}`;
  return model ? `模型 ${model}` : "";
}

function filamentUsageLabel(version?: ModelVersion | StorageFile) {
  const usage = version?.filament_usage;
  if (!usage?.known) return "";
  const summary = usage.summary_label || [usage.weight_label, usage.length_label].filter(Boolean).join(" · ");
  return summary ? `耗材 ${summary}` : "";
}

function filamentUsageTitle(version?: ModelVersion | StorageFile) {
  const usage = version?.filament_usage;
  if (!usage?.known) return "";
  return [usage.weight_label && `重量 ${usage.weight_label}`, usage.length_label && `长度 ${usage.length_label}`, usage.volume_label && `体积 ${usage.volume_label}`]
    .filter(Boolean)
    .join(" · ");
}

function jobMetaPills(printer: DashboardPrinter) {
  const libraryMeta = printer.job?.model_library;
  const cloudMeta = printer.job?.cloud_task;
  if (!printer.online || !printer.job?.active || (!libraryMeta && !cloudMeta)) return [];
  const pills: Array<{ key: string; label: string; title?: string; className: string }> = [];
  if (libraryMeta?.bed_type || cloudMeta?.bed_type) {
    const bedType = libraryMeta?.bed_type || cloudMeta?.bed_type || "";
    pills.push({
      key: "bed",
      label: `打印板 ${bedTypeLabel(bedType)}`,
      className: "job-meta-bed"
    });
  }
  if (!libraryMeta?.plate_gcode && Number(cloudMeta?.plate_index || 0) > 0) {
    pills.push({ key: "plate", label: `第 ${Number(cloudMeta?.plate_index)} 盘`, className: "job-meta-bed" });
  }
  const materialTypes = Array.from(new Set((cloudMeta?.filaments || []).map((item) => String(item.type || "").trim()).filter(Boolean)));
  if (materialTypes.length) {
    pills.push({ key: "materials", label: `材质 ${materialTypes.join(" / ")}`, className: "job-meta-filament" });
  }
  const usage = libraryMeta?.filament_usage?.known ? libraryMeta.filament_usage : cloudMeta?.filament_usage;
  if (usage?.known) {
    const weightAndLength = [usage.weight_label, usage.length_label].filter(Boolean).join(" * ");
    const label = weightAndLength || usage.summary_label || "";
    if (label) {
      pills.push({
        key: "filament",
        label: `耗材 ${label}`,
        title: [usage.weight_label && `重量 ${usage.weight_label}`, usage.length_label && `长度 ${usage.length_label}`, usage.volume_label && `体积 ${usage.volume_label}`]
          .filter(Boolean)
          .join(" · "),
        className: "job-meta-filament"
      });
    }
  }
  const time = libraryMeta?.print_time?.known ? libraryMeta.print_time : cloudMeta?.print_time;
  if (time?.known) {
    const total = time.total_label || durationLabel(time.total_seconds || 0);
    if (total) {
      pills.push({
        key: "time",
        label: `总预估 ${total}`,
        className: "job-meta-time"
      });
    }
  }
  return pills;
}

function printTimePills(version?: ModelVersion | StorageFile) {
  const time = version?.print_time;
  if (!time?.known) {
    return [{ key: "unknown", label: "预估时长：暂无" }];
  }
  const total = time.total_label || durationLabel(time.total_seconds || 0);
  const model = time.model_label || durationLabel(time.model_seconds || 0);
  const pills = [];
  if (total) pills.push({ key: "total", label: `总预估 ${total}` });
  if (model && model !== total) pills.push({ key: "model", label: `模型 ${model}` });
  return pills.length ? pills : [{ key: "unknown", label: "预估时长：暂无" }];
}

function filamentUsageDisplay(version?: ModelVersion | StorageFile) {
  return filamentUsageLabel(version) || "耗材消耗：暂无";
}

function durationLabel(seconds: number) {
  const value = Number(seconds || 0);
  if (!Number.isFinite(value) || value <= 0) return "";
  const hours = Math.floor(value / 3600);
  const minutes = Math.floor((value % 3600) / 60);
  const secs = Math.floor(value % 60);
  const parts = [];
  if (hours) parts.push(`${hours}小时`);
  if (minutes) parts.push(`${minutes}分`);
  if (secs) parts.push(`${secs}秒`);
  return parts.join("") || `${Math.round(value)}秒`;
}

function bedTypeLabel(value?: string) {
  const key = String(value || "").trim().toLowerCase();
  if (!key) return "未知板型";
  return BED_TYPE_LABELS[key] || value || "未知板型";
}

function nozzleDiameterDisplay(value?: number | string | null) {
  const diameter = Number(value);
  if (!Number.isFinite(diameter) || diameter <= 0) return "未知";
  return String(Number(diameter.toFixed(2)));
}

function bedTypeCanonical(value?: string) {
  const key = String(value || "").trim().toLowerCase().replace(/[\s-]+/g, "_");
  const aliases: Record<string, string> = {
    textured_plate: "textured_plate",
    textured_pei_plate: "textured_plate",
    "纹理_pei_板": "textured_plate",
    "纹理pei板": "textured_plate",
    supertack_plate: "supertack_plate",
    super_tack_plate: "supertack_plate",
    冷打板: "supertack_plate",
    cool_plate: "cool_plate",
    cold_plate: "cool_plate",
    冷板: "cool_plate",
    eng_plate: "eng_plate",
    engineering_plate: "eng_plate",
    工程板: "eng_plate",
    hot_plate: "hot_plate",
    高温板: "hot_plate",
    smooth_pei_plate: "smooth_pei_plate",
    "光面_pei_板": "smooth_pei_plate",
    "光面pei板": "smooth_pei_plate"
  };
  return aliases[key] || key;
}

function bedTypeMismatchWarning(current?: string, required?: string) {
  if (!String(required || "").trim()) return "";
  if (!String(current || "").trim()) return `当前打印板未维护，本次模型需要 ${bedTypeLabel(required)}`;
  if (bedTypeCanonical(current) !== bedTypeCanonical(required)) {
    return `打印板不一致：当前 ${bedTypeLabel(current)}，模型需要 ${bedTypeLabel(required)}`;
  }
  return "";
}

function storageBedTypeWarning() {
  return bedTypeMismatchWarning(activeStoragePrinter.value?.bed_type, activeStorageFile.value?.bed_type);
}

function modelCardTarget(model: ModelItem) {
  const version = model.latest_version;
  return version ? versionTarget(version) : "暂无版本参数";
}

function modelCardSpecPills(model: ModelItem) {
  const version = model.latest_version;
  if (!version) {
    return [{ key: "empty", label: "暂无版本参数", className: "model-spec-muted" }];
  }
  const modelLabel = version.printer_model?.label || version.printer_model?.model || "未知机型";
  const nozzleLabel = version.nozzle?.diameter ? `${version.nozzle.diameter}mm 喷嘴` : "未知喷嘴口径";
  return [
    { key: "model", label: modelLabel, className: "model-spec-model" },
    { key: "nozzle", label: nozzleLabel, className: "model-spec-nozzle" },
    { key: "bed", label: bedTypeLabel(version.bed_type), className: "model-spec-bed" }
  ];
}

function modelCardMaterialLabel(model: ModelItem) {
  const materials = Array.from(
    new Set(
      (plateVersionData(model.latest_version).filaments || [])
        .map((filament) => String(filament.type || "").trim().toUpperCase())
        .filter(Boolean)
    )
  );
  if (!materials.length) return "";
  if (materials.length <= 2) return materials.join("/");
  return `${materials.slice(0, 2).join("/")} +${materials.length - 2}`;
}

function modelCardPlate(model: ModelItem) {
  const version = model.latest_version;
  return version?.plate_gcode || version?.original_filename || "等待上传版本";
}

function recentVersionJobs(version: ModelVersion) {
  return (version.history?.jobs || []).slice(0, 3);
}

function jobStatusType(status?: string) {
  if (status === "ok" || status === "completed") return "success";
  if (status === "failed" || status === "error") return "danger";
  if (status === "partial_failed") return "warning";
  return "info";
}

function jobPrinterSummary(job: ModelPrintJob) {
  return historyGroups(job.items, displaySerial).map(group => group.text).join("；") || "暂无机器明细";
}

async function createModel() {
  const name = createForm.value.name.trim();
  if (!name) {
    ElMessage.warning("请填写模型名称");
    return;
  }
  savingModel.value = true;
  try {
    const data = await fetchJson<{ model: ModelDetail }>("/api/models", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name,
        group_name: createForm.value.group_name.trim(),
        tags: normalizeTags(createForm.value.tags),
        collection_id: createForm.value.collection_id
      })
    });
    recordResult("新建模型", data);
    createDialogVisible.value = false;
    createForm.value = { name: "", group_name: "", tags: [], collection_id: null };
    ElMessage.success("模型已创建");
    await loadModels();
    await openModelDetail(data.model.id);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "创建模型失败");
  } finally {
    savingModel.value = false;
  }
}

async function openModelDetail(modelId: number) {
  loadingDetail.value = true;
  detailDrawerVisible.value = true;
  try {
    const data = await fetchJson<{ model: ModelDetail }>(`/api/models/${modelId}`);
    activeModel.value = data.model;
    syncVersionInfoDrafts(data.model);
    editForm.value = {
      name: data.model.name || "",
      group_name: data.model.group_name || "",
      tags: normalizeTags(data.model.tags || []),
      collection_id: data.model.collection_id || null
    };
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取模型详情失败");
  } finally {
    loadingDetail.value = false;
  }
}

function versionTitle(version: ModelVersion) {
  return version.display_name?.trim() || version.original_filename || "未命名版本";
}

function syncVersionInfoDrafts(model: ModelDetail | null) {
  const drafts: Record<number, { display_name: string; notes: string }> = {};
  (model?.versions || []).forEach((version) => {
    if (!version.id) return;
    drafts[Number(version.id)] = {
      display_name: version.display_name || "",
      notes: version.notes || ""
    };
  });
  versionInfoDrafts.value = drafts;
  editingVersionInfo.value = {};
  savingVersionInfo.value = {};
}

function beginEditVersionInfo(version: ModelVersion) {
  if (!version.id) return;
  versionInfoDrafts.value = {
    ...versionInfoDrafts.value,
    [Number(version.id)]: {
      display_name: version.display_name || "",
      notes: version.notes || ""
    }
  };
  editingVersionInfo.value = { ...editingVersionInfo.value, [Number(version.id)]: true };
}

function cancelEditVersionInfo(version: ModelVersion) {
  if (!version.id) return;
  versionInfoDrafts.value = {
    ...versionInfoDrafts.value,
    [Number(version.id)]: {
      display_name: version.display_name || "",
      notes: version.notes || ""
    }
  };
  editingVersionInfo.value = { ...editingVersionInfo.value, [Number(version.id)]: false };
}

async function saveVersionInfo(version: ModelVersion) {
  if (!version.id || !activeModel.value) return;
  const versionId = Number(version.id);
  const draft = versionInfoDrafts.value[versionId] || { display_name: "", notes: "" };
  savingVersionInfo.value = { ...savingVersionInfo.value, [versionId]: true };
  try {
    const data = await fetchJson<{ version: ModelVersion }>(`/api/model-versions/${versionId}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        display_name: draft.display_name.trim(),
        notes: draft.notes.trim()
      })
    });
    recordResult("保存模型版本备注", data);
    activeModel.value = {
      ...activeModel.value,
      versions: (activeModel.value.versions || []).map((item) => (Number(item.id) === versionId ? { ...item, ...data.version } : item))
    };
    editingVersionInfo.value = { ...editingVersionInfo.value, [versionId]: false };
    ElMessage.success("版本信息已保存");
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存版本信息失败");
  } finally {
    savingVersionInfo.value = { ...savingVersionInfo.value, [versionId]: false };
  }
}

async function saveActiveModel() {
  if (!activeModel.value) return;
  const name = editForm.value.name.trim();
  if (!name) {
    ElMessage.warning("模型名称不能为空");
    return;
  }
  savingModel.value = true;
  try {
    const data = await fetchJson<{ model: ModelDetail }>(`/api/models/${activeModel.value.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name,
        group_name: editForm.value.group_name.trim(),
        tags: normalizeTags(editForm.value.tags),
        collection_id: editForm.value.collection_id
      })
    });
    recordResult("保存模型信息", data);
    activeModel.value = data.model;
    editForm.value = {
      name: data.model.name || "",
      group_name: data.model.group_name || "",
      tags: normalizeTags(data.model.tags || []),
      collection_id: data.model.collection_id || null
    };
    ElMessage.success("模型信息已保存");
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存模型失败");
  } finally {
    savingModel.value = false;
  }
}

function openUploadDialog() {
  uploadFiles.value = [];
  uploadDialogVisible.value = true;
}

async function uploadVersion() {
  if (!activeModel.value) return;
  const raw = uploadFiles.value[0]?.raw;
  if (!raw) {
    ElMessage.warning("请选择 3MF 文件");
    return;
  }
  if (!isThreeMfFile(raw)) {
    uploadFiles.value = [];
    ElMessage.warning("请选择 .3mf 或 .gcode.3mf 文件");
    return;
  }
  uploadingVersion.value = true;
  try {
    const form = new FormData();
    form.append("model_file", raw);
    const data = await fetchJson(`/api/models/${activeModel.value.id}/versions`, {
      method: "POST",
      body: form
    });
    recordResult("上传模型版本", data);
    uploadDialogVisible.value = false;
    ElMessage.success("版本已上传");
    await openModelDetail(activeModel.value.id);
    await loadModels();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "上传版本失败");
  } finally {
    uploadingVersion.value = false;
  }
}

async function deleteActiveModel() {
  if (!activeModel.value) return;
  try {
    await ElMessageBox.confirm(`确认删除模型「${activeModel.value.name}」？版本文件和历史记录都会删除。`, "删除模型", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消"
    });
    const data = await fetchJson(`/api/models/${activeModel.value.id}?confirm=true`, { method: "DELETE" });
    recordResult("删除模型", data);
    detailDrawerVisible.value = false;
    activeModel.value = null;
    ElMessage.success("模型已删除");
    await loadModels();
  } catch (error) {
    if (error !== "cancel") {
      ElMessage.error(error instanceof Error ? error.message : "删除模型失败");
    }
  }
}

async function deleteVersion(version: ModelVersion) {
  if (!version.id || !activeModel.value) return;
  try {
    await ElMessageBox.confirm(`确认删除 v${version.version_no || ""}？`, "删除版本", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消"
    });
    const data = await fetchJson(`/api/model-versions/${version.id}`, { method: "DELETE" });
    recordResult("删除模型版本", data);
    ElMessage.success("版本已删除");
    await openModelDetail(activeModel.value.id);
    await loadModels();
  } catch (error) {
    if (error !== "cancel") {
      ElMessage.error(error instanceof Error ? error.message : "删除版本失败");
    }
  }
}

function cloudPrintPrinterBlockReason(printer?: DashboardPrinter | null) {
  if (printer?.print_block_reason) return printer.print_block_reason;
  if (!printer?.online) return "打印机离线，不能云打印";
  if (printer.job?.active) return "打印机正在执行任务，不能重复下发";
  const status = String(printer.print_status || printer.job?.status?.state || "").trim().toLowerCase();
  if (!status || status.includes("待同步") || status.includes("unknown")) return "尚未收到可靠的打印机状态";
  if (status.includes("pause") || status.includes("暂停")) return "打印机存在暂停任务，不能重复下发";
  return "";
}

const cloudPrintSelectedPlate = computed(() =>
  (cloudPrintDetails.value?.plates || []).find((plate) => Number(plate.index) === Number(cloudPrintPlateIndex.value)) || null
);

const cloudPrintAMSOptions = computed(() =>
  (cloudPrintPrinter.value?.storage_context?.ams_options || []).filter((option) => !option.external)
);

const cloudPrintExternalOption = computed(() =>
  (cloudPrintPrinter.value?.storage_context?.ams_options || []).find((option) => option.external)
);

const cloudPrintFilamentCount = computed(() => {
  const plate = cloudPrintSelectedPlate.value;
  return plate?.filament_indices?.length || plate?.filament_types?.length || 0;
});

const cloudPrintCanSubmit = computed(
  () =>
    Boolean(cloudPrintUploadToken.value && cloudPrintSelectedPlate.value && cloudPrintPrinter.value) &&
    !cloudPrintPrinterBlockReason(cloudPrintPrinter.value) &&
    Boolean(cloudPrintCapability.value?.available) &&
    ((!cloudPrintUseAMS.value && Boolean(cloudPrintExternalOption.value)) ||
      (cloudPrintFilamentCount.value > 0 &&
        cloudPrintMappings.value.length === cloudPrintFilamentCount.value &&
        cloudPrintMappings.value.every(Boolean)))
);

async function loadCloudPrintCapability() {
  cloudPrintCapabilityLoading.value = true;
  try {
    const data = await fetchJson<{ cloud_print?: CloudPrintCapability }>("/api/cloud-print/capability");
    cloudPrintCapability.value = data.cloud_print || { available: false, reason: "云打印运行环境不可用" };
  } catch (error) {
    cloudPrintCapability.value = { available: false, reason: error instanceof Error ? error.message : "云打印运行环境检测失败" };
  } finally {
    cloudPrintCapabilityLoading.value = false;
  }
}

async function openCloudPrintDialog(printer: DashboardPrinter) {
  const reason = cloudPrintPrinterBlockReason(printer);
  if (reason) {
    ElMessage.warning(reason);
    return;
  }
  cloudPrintPrinter.value = printer;
  cloudPrintUploadFiles.value = [];
  cloudPrintUploadToken.value = "";
  cloudPrintDetails.value = null;
  cloudPrintPlateIndex.value = null;
  cloudPrintProjectName.value = "";
  cloudPrintBedType.value = "";
  cloudPrintUseAMS.value = true;
  cloudPrintMappings.value = [];
  cloudPrintOptions.value = { ...readBatchPrintOptions() };
  if (!printerSupportsAdvancedCalibration(printer)) {
    cloudPrintOptions.value.flow_cali = false;
    cloudPrintOptions.value.vibration_cali = false;
  }
  cloudPrintDialogVisible.value = true;
  await loadCloudPrintCapability();
}

function resetCloudPrintMappings() {
  const count = cloudPrintFilamentCount.value;
  if (!cloudPrintUseAMS.value) {
    cloudPrintMappings.value = [];
    return;
  }
  cloudPrintMappings.value = defaultAmsMappings(count, cloudPrintAMSOptions.value);
}

function selectCloudPrintPlate(value: string | number | boolean | undefined) {
  cloudPrintPlateIndex.value = Number(value || 0) || null;
  cloudPrintBedType.value = cloudPrintSelectedPlate.value?.bed_type || cloudPrintDetails.value?.recommended_bed_type || "";
  resetCloudPrintMappings();
}

function selectCloudPrintSource(value: string | number | boolean | undefined) {
  cloudPrintUseAMS.value = value !== "external";
  resetCloudPrintMappings();
}

async function cloudPrintFileChanged(file: UploadFile) {
  const raw = file.raw;
  cloudPrintUploadFiles.value = file ? [file] : [];
  cloudPrintUploadToken.value = "";
  cloudPrintDetails.value = null;
  if (!raw) return;
  if (!isThreeMfFile(raw)) {
    cloudPrintUploadFiles.value = [];
    ElMessage.warning("请选择已切片的 .3mf 或 .gcode.3mf 文件");
    return;
  }
  cloudPrintUploading.value = true;
  try {
    const form = new FormData();
    form.append("model_file", raw);
    const data = await fetchJson<{ token?: string; details?: CloudPrintUploadDetails }>("/api/cloud-print/uploads", { method: "POST", body: form });
    cloudPrintUploadToken.value = data.token || "";
    cloudPrintDetails.value = data.details || null;
    cloudPrintProjectName.value = String(data.details?.name || raw.name).replace(/\.gcode\.3mf$/i, "").replace(/\.3mf$/i, "");
    selectCloudPrintPlate(data.details?.recommended_plate || data.details?.plates?.[0]?.index || 1);
    ElMessage.success("切片文件解析完成");
  } catch (error) {
    cloudPrintUploadFiles.value = [];
    ElMessage.error(error instanceof Error ? error.message : "切片文件解析失败");
  } finally {
    cloudPrintUploading.value = false;
  }
}

async function submitCloudPrintUpload() {
  const printer = cloudPrintPrinter.value;
  if (!printer || !cloudPrintUploadToken.value || !cloudPrintSelectedPlate.value) return;
  const reason = cloudPrintPrinterBlockReason(printer);
  if (reason) {
    ElMessage.warning(reason);
    return;
  }
  cloudPrintSubmitting.value = true;
  try {
    const data = await fetchJson<Record<string, any>>(`/api/cloud-print/uploads/${cloudPrintUploadToken.value}/dispatch`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        serial: printer.serial,
        plate: cloudPrintPlateIndex.value,
        project_name: cloudPrintProjectName.value,
        bed_type: cloudPrintBedType.value,
        use_ams: cloudPrintUseAMS.value,
        ams_mapping: cloudPrintUseAMS.value ? cloudPrintMappings.value.map((value) => Number(value)) : ["__external_spool__"],
        options: cloudPrintOptions.value
      })
    });
    recordResult("云打印切片文件", data, data.ok !== false);
    if (data.ok === false) throw new Error(String(data.error || "云打印未确认进入任务"));
    ElMessage.success("云打印已下发并确认");
    cloudPrintDialogVisible.value = false;
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "云打印下发失败");
  } finally {
    cloudPrintSubmitting.value = false;
  }
}

async function prepareBatchPrint(version: ModelVersion) {
  const p=currentPlate(version);if(!version.id||!p?.printable)return;
  batchPlate.value=p.index;plateDialog.value=false;
  cancelBatchPostPrintRefresh();
  batchPendingPrintSerials.value = {};
  activeBatchVersionId.value = Number(version.id);
  batchPrintOptions.value = readBatchPrintOptions();
  batchTransport.value = "local";
  batchDialogVisible.value = true;
  await loadBatchPrintData(Number(version.id), { resetUi: true, resultTitle: "准备批量打印" });
}

async function changeBatchTransport(value: string | number | boolean | undefined) {
  const transport = value === "cloud" ? "cloud" : "local";
  if (batchTransport.value === transport || !activeBatchVersionId.value) return;
  batchTransport.value = transport;
  await loadBatchPrintData(activeBatchVersionId.value, { resetUi: true, resultTitle: transport === "cloud" ? "准备云批量打印" : "准备本地批量打印" });
}

async function refreshBatchPrinters() {
  if (!activeBatchVersionId.value) return;
  const ok = await loadBatchPrintData(activeBatchVersionId.value, { resetUi: false, resultTitle: "刷新批量打印机信息" });
  if (ok) ElMessage.success("打印机信息已刷新");
}

async function loadBatchPrintData(versionId: number, options: { resetUi: boolean; resultTitle: string }) {
  batchLoading.value = true;
  const previousChecked = options.resetUi ? {} : { ...batchChecked.value };
  const previousMappings = options.resetUi ? {} : { ...batchMappings.value };
  if (options.resetUi) {
    batchData.value = null;
    batchRun.value = newDispatch();
    batchChecked.value = {};
    batchMappings.value = {};
    batchPendingPrintSerials.value = {};
    batchGroup.value = "";
    batchStatus.value = "all";
    batchQuery.value = "";
  }
  try {
    const data = await fetchJson<BatchPrintPayload>(`/api/model-versions/${versionId}/prepare-print`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ plate:batchPlate.value, transport: batchTransport.value })
    });
    recordResult(options.resultTitle, data);
    batchData.value = data;
    const nextMappings: Record<string, string[]> = {};
    const nextChecked: Record<string, boolean> = {};
    (data.printers || []).forEach((item) => {
      const serial = batchPrinterKey(item);
      const filamentCount = batchFilamentCount(item);
      if (!serial) return;
      if (batchPrinterSelectable(item) && previousChecked[serial]) {
        nextChecked[serial] = true;
      }
      if (batchPrinterSelectable(item) && filamentCount && item.ams_options?.length) {
        const defaults = defaultAmsMappings(filamentCount, item.ams_options);
        const allowed = new Set((item.ams_options || []).map((option) => amsOptionValue(option)).filter(Boolean));
        const current = previousMappings[serial] || [];
        nextMappings[serial] = Array.from({ length: filamentCount }, (_, index) => {
          const selected = current[index] || "";
          return selected && allowed.has(selected) ? selected : defaults[index] || "";
        });
      }
    });
    batchMappings.value = nextMappings;
    batchChecked.value = nextChecked;
    sanitizeBatchPrintOptionsForTargets();
    return true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "准备打印失败");
    return false;
  } finally {
    batchLoading.value = false;
  }
}

function batchPrinterKey(item: BatchPrinterItem) {
  return item.printer?.serial || "";
}

function amsOptionValue(option?: { raw_id?: string } | null) {
  return option?.raw_id === undefined || option.raw_id === null ? "" : String(option.raw_id);
}

function amsOptionLabel(option?: AmsOption | null) {
  return [option?.label || option?.raw_id || "未知通道", option?.type, option?.name].filter(Boolean).join(" · ");
}

function displayColor(value?: string | null, fallback = "#f8fafc") {
  const color = String(value || "").trim();
  if (!color) return fallback;
  const hex = color.startsWith("#") ? color.slice(1) : color;
  if (/^[0-9a-fA-F]{6,8}$/.test(hex)) return `#${hex.slice(0, 6)}`;
  return color;
}

function defaultAmsMappings(filamentCount: number, options?: Array<{ raw_id?: string }>) {
  const firstOption = amsOptionValue(options?.[0]);
  if (!filamentCount || !firstOption) return [];
  return Array.from({ length: filamentCount }, () => firstOption);
}

function printerSupportsAdvancedCalibration(printer?: DashboardPrinter | null) {
  const model = String(printer?.model || "").toUpperCase().replace(/[\s-]/g, "");
  return !model.includes("P1S");
}

function advancedCalibrationDisabledTitle(disabled: boolean) {
  return disabled ? "P1S 机型不支持流量校准、振动校准" : "";
}

function batchTargetItemsForOptions() {
  const all = batchData.value?.printers || [];
  const selected = all.filter((item) => {
    const serial = batchPrinterKey(item);
    return serial && batchChecked.value[serial] && batchPrinterSelectable(item);
  });
  return selected.length ? selected : all.filter((item) => batchPrinterSelectable(item));
}

const batchAdvancedCalibrationDisabled = computed(() => {
  const targets = batchTargetItemsForOptions();
  return targets.some((item) => !printerSupportsAdvancedCalibration(item.printer));
});

function sanitizeBatchPrintOptionsForTargets() {
  if (!batchAdvancedCalibrationDisabled.value) return;
  batchPrintOptions.value = {
    ...batchPrintOptions.value,
    flow_cali: false,
    vibration_cali: false
  };
  saveBatchPrintOptions();
}

function storageAdvancedCalibrationDisabled() {
  return !printerSupportsAdvancedCalibration(activeStoragePrinter.value);
}

function sanitizeStoragePrintOptions() {
  if (!storageAdvancedCalibrationDisabled()) return;
  storagePrintForm.value = {
    ...storagePrintForm.value,
    flow_cali: false,
    vibration_cali: false
  };
}

function storageFilamentOptions() {
  const options = storageState(activeStoragePrinter.value?.serial || "").ams_options || [];
  const filamentCount = activeStorageFile.value?.filaments?.length || 0;
  return filamentCount > 1 ? options.filter((option) => !option.external) : options;
}

function batchFilamentCount(item: BatchPrinterItem) {
  return item.requirements?.filaments?.length || 0;
}

function completeBatchMapping(item: BatchPrinterItem) {
  const serial = batchPrinterKey(item);
  const filamentCount = batchFilamentCount(item);
  if (!serial || !filamentCount) return [];
  const defaults = defaultAmsMappings(filamentCount, item.ams_options);
  const current = batchMappings.value[serial] || [];
  return Array.from({ length: filamentCount }, (_, index) => current[index] || defaults[index] || "");
}

function ensureBatchMappingDefaults(item: BatchPrinterItem) {
  const serial = batchPrinterKey(item);
  if (!serial || !batchFilamentCount(item) || !item.ams_options?.length) return;
  const next = completeBatchMapping(item);
  batchMappings.value = { ...batchMappings.value, [serial]: next };
}

function batchPrinterGroups() {
  return Array.from(new Set((batchData.value?.printers || []).map((item) => item.printer?.machine_group || "未分组"))).sort((a, b) =>
    a.localeCompare(b, "zh-CN")
  );
}

function batchStatusKey(item: BatchPrinterItem) {
  if (batchPendingPrintSerials.value[batchPrinterKey(item)]) return "dispatching";
  const printer = item.printer;
  const text = [printer?.print_status, item.job_status?.state, item.job_status?.label].filter(Boolean).join(" ").toLowerCase();
  if (!printer?.online) return "offline";
  if (text.includes("print") || text.includes("run") || text.includes("打印中")) return "running";
  if (text.includes("pause") || text.includes("暂停")) return "paused";
  if (!item.eligible) return "ineligible";
  if (text.includes("idle") || text.includes("空闲")) return "idle";
  return "eligible";
}

function batchPrinterSelectable(item: BatchPrinterItem) {
  return Boolean(item.eligible) && !["dispatching", "running", "paused", "offline"].includes(batchStatusKey(item));
}

function batchStatusLabel(item: BatchPrinterItem) {
  const labels: Record<string, string> = {
    eligible: "可打印",
    idle: "空闲",
    paused: "暂停",
    dispatching: "已下发，待刷新",
    running: "打印中",
    ineligible: "不可打印",
    offline: "离线"
  };
  return labels[batchStatusKey(item)] || "待同步";
}

function batchStatusType(item: BatchPrinterItem) {
  const types: Record<string, "success" | "warning" | "danger" | "info" | "primary"> = {
    eligible: "success",
    idle: "success",
    paused: "warning",
    dispatching: "primary",
    running: "primary",
    ineligible: "warning",
    offline: "danger"
  };
  return types[batchStatusKey(item)] || "info";
}

function batchPrinterSortRank(item: BatchPrinterItem) {
  const ranks: Record<string, number> = {
    eligible: 0,
    idle: 1,
    paused: 2,
    dispatching: 3,
    running: 3,
    ineligible: 10,
    offline: 20
  };
  return ranks[batchStatusKey(item)] ?? 30;
}

function batchPrinterSortText(item: BatchPrinterItem) {
  const printer = item.printer;
  return [printer?.machine_group || "未分组", printer?.name || printer?.serial || ""].join(" ");
}

function batchSearchText(item: BatchPrinterItem) {
  const printer = item.printer;
  return [printer?.name, printer?.serial, printer?.machine_group, printer?.model, printer?.print_status, item.reasons?.join(" ")]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
}

const filteredBatchPrinters = computed(() => {
  const query = batchQuery.value.trim().toLowerCase();
  return (batchData.value?.printers || [])
    .filter((item) => {
      const group = item.printer?.machine_group || "未分组";
      const status = batchStatusKey(item);
      const groupOk = !batchGroup.value || batchGroup.value === group;
      const statusOk =
        batchStatus.value === "all" ||
        (batchStatus.value === "eligible" && batchPrinterSelectable(item)) ||
        (batchStatus.value === "ineligible" && !batchPrinterSelectable(item)) ||
        batchStatus.value === status;
      const queryOk = !query || batchSearchText(item).includes(query);
      return groupOk && statusOk && queryOk;
    })
    .sort((left, right) => {
      const rankDiff = batchPrinterSortRank(left) - batchPrinterSortRank(right);
      if (rankDiff) return rankDiff;
      return batchPrinterSortText(left).localeCompare(batchPrinterSortText(right), "zh-CN");
    });
});

const batchStats = computed(() => {
  const all = batchData.value?.printers || [];
  const visible = filteredBatchPrinters.value;
  const selected = all.filter((item) => {
    const serial = batchPrinterKey(item);
    return serial && batchChecked.value[serial];
  });
  return {
    total: all.length,
    visible: visible.length,
    visibleEligible: visible.filter((item) => batchPrinterSelectable(item)).length,
    selected: selected.length,
    selectedVisible: visible.filter((item) => {
      const serial = batchPrinterKey(item);
      return serial && batchChecked.value[serial];
    }).length
  };
});

function setBatchChecked(item: BatchPrinterItem, value: boolean) {
    const serial = batchPrinterKey(item);
    if (!serial) return;
    if (value && !batchPrinterSelectable(item)) {
      ElMessage.warning(`${item.printer?.name || displaySerial(serial)} 当前不可批量打印`);
      return;
    }
  if (value) ensureBatchMappingDefaults(item);
  batchChecked.value = { ...batchChecked.value, [serial]: value };
  sanitizeBatchPrintOptionsForTargets();
}

function setVisibleBatchChecked(value: boolean) {
  const next = { ...batchChecked.value };
  const nextMappings = { ...batchMappings.value };
  filteredBatchPrinters.value.forEach((item) => {
    const serial = batchPrinterKey(item);
    if (serial && batchPrinterSelectable(item)) {
      next[serial] = value;
      if (value && batchFilamentCount(item) && item.ams_options?.length) {
        nextMappings[serial] = completeBatchMapping(item);
      }
    }
  });
  batchChecked.value = next;
  batchMappings.value = nextMappings;
  sanitizeBatchPrintOptionsForTargets();
}

function batchMappingValue(serial: string, index: number) {
  return batchMappings.value[serial]?.[index] || "";
}

function setBatchMapping(serial: string, index: number, value: string) {
  const next = [...(batchMappings.value[serial] || [])];
  next[index] = value;
  batchMappings.value = { ...batchMappings.value, [serial]: next };
}

function batchPrintOptionsLabel() {
  const options = batchPrintOptions.value;
  const enabled = [
    options.bed_leveling && "热床调平",
    options.flow_cali && "流量校准",
    options.vibration_cali && "振动校准",
    options.timelapse && "延时摄影"
  ].filter(Boolean);
  return enabled.length ? `打印选项：${enabled.join("、")}` : "打印选项：全部关闭";
}

async function submitBatchPrint() {
  if (!activeBatchVersionId.value) return;
  sanitizeBatchPrintOptionsForTargets();
  saveBatchPrintOptions();
  const printersPayload = collectBatchPrintersPayload();
  if (!printersPayload.length) return;
  pendingBatchPrinters.value = printersPayload;
  batchRun.value = newDispatch(printersPayload);
  batchPaced.value = true;
  batchGrouped.value = false;
  batchBackground.value = !!batchData.value?.background_dispatch;
  batchSeconds.value = "60";
  batchRefreshSerialsAfterClose.value = [];
  batchProgressTitle.value = batchData.value?.model?.name || (batchData.value?.version ? versionTitle(batchData.value.version) : "") || "批量打印";
  batchProgressDialogVisible.value = true;
}

function collectBatchPrintersPayload() {
  if (!activeBatchVersionId.value) return [];
  for (const item of batchData.value?.printers || []) {
    const serial = batchPrinterKey(item);
    if (!serial || !batchChecked.value[serial]) continue;
    if (!batchPrinterSelectable(item)) {
      ElMessage.warning(`${item.printer?.name || displaySerial(serial)} 当前不可批量打印，请重新选择打印机`);
      return [];
    }
    const filamentCount = batchFilamentCount(item);
    if (!filamentCount) continue;
    const mapping = completeBatchMapping(item);
    if (mapping.length < filamentCount || mapping.some((value) => !value)) {
      ElMessage.warning(`请为 ${item.printer?.name || displaySerial(serial)} 的每个耗材选择耗材通道`);
      return [];
    }
    batchMappings.value = { ...batchMappings.value, [serial]: mapping };
  }
  const printersPayload = (batchData.value?.printers || [])
    .filter((item) => {
      const serial = batchPrinterKey(item);
      return serial && batchChecked.value[serial] && batchPrinterSelectable(item);
    })
    .map((item) => {
      const serial = batchPrinterKey(item);
      return { serial, machine_group: item.printer?.machine_group, printer_name: item.printer?.name || undefined, ams_mapping: completeBatchMapping(item).filter(Boolean) };
    });
  if (!printersPayload.length) {
    ElMessage.warning("请选择至少一台打印机");
    return [];
  }
  return printersPayload;
}

function markBatchPrinterDispatched(serial: string) {
  const normalized = String(serial || "").trim();
  if (!normalized) return;
  batchPendingPrintSerials.value = { ...batchPendingPrintSerials.value, [normalized]: true };
  batchChecked.value = { ...batchChecked.value, [normalized]: false };
}

function clearBatchPendingPrintSerials(serials: string[]) {
  if (!serials.length) return;
  const next = { ...batchPendingPrintSerials.value };
  serials.forEach((serial) => delete next[serial]);
  batchPendingPrintSerials.value = next;
}

function mergeRefreshedBatchPrinters(items: BatchPrinterItem[]) {
  if (!batchData.value || !items.length) return;
  const updates = new Map<string, BatchPrinterItem>();
  items.forEach((item) => {
    const serial = batchPrinterKey(item);
    if (serial) updates.set(serial, item);
  });
  batchData.value = {
    ...batchData.value,
    printers: (batchData.value.printers || []).map((item) => updates.get(batchPrinterKey(item)) || item)
  };
}

function cancelBatchPostPrintRefresh() {
  if (batchPostPrintRefreshTimer) {
    window.clearTimeout(batchPostPrintRefreshTimer);
    batchPostPrintRefreshTimer = undefined;
  }
}

function scheduleBatchPrintersAfterProgressClose(serials: string[]) {
  const versionId = activeBatchVersionId.value;
  const targets = Array.from(new Set(serials.filter(Boolean)));
  if (!versionId || !targets.length) return;
  cancelBatchPostPrintRefresh();
  batchPostPrintRefreshTimer = window.setTimeout(() => {
    batchPostPrintRefreshTimer = undefined;
    if (!batchDialogVisible.value || activeBatchVersionId.value !== versionId) return;
    void refreshBatchPrintersAfterProgressClose(targets, versionId);
  }, 5000);
}

async function refreshBatchPrintersAfterProgressClose(serials: string[], versionId: number) {
  if (activeBatchVersionId.value !== versionId || !batchDialogVisible.value || !serials.length) return;
  let failedRefreshes = 0;
  const refreshedSerials: string[] = [];
  try {
    for (let offset = 0; offset < serials.length; offset += 3) {
      const chunk = serials.slice(offset, offset + 3);
      const results = await Promise.allSettled(
        chunk.map((serial) => fetchJson(`/api/printers/${encodeURIComponent(serial)}/refresh`, { method: "POST" }))
      );
      results.forEach((result, index) => {
        if (result.status === "fulfilled") refreshedSerials.push(chunk[index]);
        else failedRefreshes += 1;
      });
    }
    if (!batchDialogVisible.value || activeBatchVersionId.value !== versionId || !refreshedSerials.length) return;
    const data = await fetchJson<BatchPrintPayload>(`/api/model-versions/${versionId}/prepare-print`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ plate:batchPlate.value, serials: refreshedSerials, transport: batchTransport.value })
    });
    recordResult("批量打印后定向刷新打印机信息", data);
    if (!batchDialogVisible.value || activeBatchVersionId.value !== versionId) return;
    const refreshedItems = data.printers || [];
    mergeRefreshedBatchPrinters(refreshedItems);
    clearBatchPendingPrintSerials(refreshedItems.map(batchPrinterKey).filter(Boolean));
    sanitizeBatchPrintOptionsForTargets();
    ElMessage.success(failedRefreshes ? "成功机器状态已更新，部分机器实时状态获取失败" : "成功机器状态已自动刷新");
  } catch (error) {
    if (batchDialogVisible.value && activeBatchVersionId.value === versionId) {
      ElMessage.warning(error instanceof Error ? error.message : "成功机器状态刷新失败");
    }
  }
}

function handleBatchProgressClosed() {
  const serials = [...batchRefreshSerialsAfterClose.value];
  batchRefreshSerialsAfterClose.value = [];
  if (serials.length) scheduleBatchPrintersAfterProgressClose(serials);
}

function handleBatchDialogClosed() {
  cancelBatchPostPrintRefresh();
  batchRefreshSerialsAfterClose.value = [];
  batchPendingPrintSerials.value = {};
}

function closeBatchProgressDialog() {
  if (batchSubmitting.value) return;
  batchProgressDialogVisible.value = false;
}

function handleBatchProgressDialogClose(done: () => void) {
  if (batchSubmitting.value) {
    ElMessage.warning("批量打印执行中，请等待当前步骤完成");
    return;
  }
  done();
}

async function stopBatchPending() {
  const run = batchRun.value;
  if (!run.jobId || run.finished || run.stopping || run.started >= run.steps.length) return;
  run.stopping = true;
  try {
    await fetchJson(`/api/model-print-jobs/${run.jobId}/stop-pending`, { method: "POST" });
  } catch (error) {
    run.stopping = false;
    if (!run.finished) ElMessage.error(error instanceof Error ? error.message : "停止后续下发失败");
  }
}

async function startBatchProgressRun() {
  if (!activeBatchVersionId.value || !batchReview.value || !pendingBatchPrinters.value.length || batchPlan.value.error) return;
  if (batchSubmitting.value) return;
  batchSubmitting.value = true;
  const payload = {
    plate: batchPlate.value, printers: pendingBatchPrinters.value, options: batchPrintOptions.value,
    transport: batchTransport.value, start_interval_seconds: batchPlan.value.seconds, grouped: batchPlan.value.grouped
  };
  if (batchBackground.value) {
    try {
      const accepted = await fetchJson<{ id: number }>(`/api/model-versions/${activeBatchVersionId.value}/batch-print-queue`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload)
      });
      batchProgressDialogVisible.value = false;
      batchDialogVisible.value = false;
      openQueue(accepted.id);
    } catch (error) {
      ElMessage.error((error instanceof Error ? error.message : "提交未确认") + "。请先查看下发队列，勿重复提交。");
    } finally { batchSubmitting.value = false; }
    return;
  }
  batchRun.value = newDispatch(batchPlan.value.ordered);
  batchProgressRunning.value = true;
  const run = batchRun.value;
  try {
    await streamDispatch(`/api/model-versions/${activeBatchVersionId.value}/batch-print-stream`, payload, event => {
      updateDispatch(run, event);
      if (event.event === "printer_done" && event.result.ok) markBatchPrinterDispatched(event.result.serial);
      if (event.event === "complete") recordResult("批量打印", event.result, event.result.ok);
    }, redirectToSystemLogin);
  } catch (error) {
    interruptDispatch(run, error);
    ElMessage.error(run.summary);
  } finally {
    batchRefreshSerialsAfterClose.value = Object.keys(batchPendingPrintSerials.value);
    batchSubmitting.value = false;
    batchProgressRunning.value = false;
  }
  if (run.result && activeModel.value?.id) {
    try {
      await openModelDetail(activeModel.value.id);
      await loadModels();
    } catch { ElMessage.warning("下发已结束，模型记录刷新失败"); }
  }
}

function setLoginStatus(text: string, type: "success" | "warning" | "error" | "info") {
  loginStatus.value = text;
  loginStatusType.value = type;
}

function setCloudPrinterList(printers: CloudPrinter[], options: { preserveExistingEmpty?: boolean; preserveSelection?: boolean } = {}) {
  const nextPrinters = options.preserveExistingEmpty && !printers.length && cloudPrinters.value.length ? cloudPrinters.value : printers;
  cloudPrinters.value = nextPrinters;
  const unimportedSerials = new Set(nextPrinters.filter((printer) => !printer.imported).map((printer) => printer.serial));
  const shouldPreserveSelection = Boolean(options.preserveSelection && cloudSelectionTouched.value);
  const keptSelections = shouldPreserveSelection
    ? selectedCloudSerials.value.filter((serial) => unimportedSerials.has(serial))
    : [];
  selectedCloudSerials.value = shouldPreserveSelection ? keptSelections : Array.from(unimportedSerials);
}

function startRelogin() {
  loginFormVisible.value = true;
  loginStep.value = "account";
  loginStatus.value = "";
  loginForm.value.code = "";
}

function applyCloudAccountPayload(data: CloudAccountsResponse) {
  const nextSession = data.session || null;
  if (nextSession) nextSession.label = cloudAccountLabel(nextSession) || nextSession.username || "";
  sessionInfo.value = nextSession;
  cloudAccounts.value = data.accounts || data.cloud_accounts || cloudAccounts.value;
  if (data.cloud_printer_cache) {
    cloudSelectionTouched.value = false;
    setCloudPrinterList(data.cloud_printer_cache.printers || []);
    cloudCache.value = {
      refreshed_at: data.cloud_printer_cache.refreshed_at || "",
      last_error: data.cloud_printer_cache.last_error || ""
    };
  }
}

async function loadCloudAccounts() {
  try {
    const data = await fetchJson<CloudAccountsResponse>("/api/cloud/accounts");
    applyCloudAccountPayload(data);
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "读取拓竹云账号失败", "error");
  }
}

async function switchCloudAccount(account: CloudAccount) {
  const uid = account.uid;
  if (uid === undefined || uid === null || account.active) return;
  switchingCloudUid.value = uid;
  try {
    const data = await fetchJson<CloudAccountsResponse>(`/api/cloud/accounts/${uid}/switch`, { method: "POST" });
    recordResult("切换拓竹云账号", data);
    resetCloudCameraStateForAccountSwitch();
    applyCloudAccountPayload(data);
    loginFormVisible.value = false;
    selectedDashboardGroup.value = "__all__";
    saveDashboardGroupFilter("__all__");
    batchData.value = null;
    batchChecked.value = {};
    batchMappings.value = {};
    await loadPrinters();
    await loadCloudPrinters();
    setLoginStatus(`已切换到 ${cloudAccountLabel(data.session) || data.session?.username || `u_${uid}`}`, "success");
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "切换拓竹云账号失败", "error");
  } finally {
    switchingCloudUid.value = null;
  }
}

async function startEditCloudAlias(account: CloudAccount) {
  aliasEditingUid.value = account.uid ?? null;
  aliasDraft.value = account.display_name || account.label || account.username || "";
}

async function saveCloudAlias(account: CloudAccount) {
  const uid = account.uid;
  if (uid === undefined || uid === null || aliasSaving.value) return;
  aliasSaving.value = true;
  try {
    const data = await fetchJson<CloudAccountsResponse | { ok?: boolean; account?: CloudAccount; accounts?: CloudAccount[] }>(`/api/cloud/accounts/${uid}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ display_name: aliasDraft.value.trim() })
    });
    recordResult("保存云账号备注", data);
    applyCloudAccountPayload(data as CloudAccountsResponse);
    aliasEditingUid.value = null;
    aliasDraft.value = "";
    ElMessage.success("备注已保存");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "备注保存失败");
  } finally {
    aliasSaving.value = false;
  }
}

function cancelCloudAliasEdit() {
  aliasEditingUid.value = null;
  aliasDraft.value = "";
}

async function sendCloudCode() {
  const account = loginForm.value.account.trim();
  if (!account) {
    setLoginStatus("请先填写账号", "warning");
    return;
  }
  accountLoading.value = true;
  try {
    const body = new FormData();
    body.append("account", account);
    const data = await fetchJson("/api/cloud/send-code", { method: "POST", body });
    recordResult("发送验证码", data);
    loginStep.value = "code";
    setLoginStatus("验证码已发送，请填写收到的验证码", "success");
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "验证码发送失败", "error");
  } finally {
    accountLoading.value = false;
  }
}

async function loginWithCode() {
  const account = loginForm.value.account.trim();
  const code = loginForm.value.code.trim();
  if (!account || !code) {
    setLoginStatus("请填写账号和验证码", "warning");
    return;
  }
  accountLoading.value = true;
  try {
    const body = new FormData();
    body.append("account", account);
    body.append("code", code);
    const data = await fetchJson<CloudAccountsResponse>("/api/cloud/login-code", {
      method: "POST",
      body
    });
    recordResult("验证码登录", data);
    sessionInfo.value = data.session || { username: account, has_access_token: true };
    cloudAccounts.value = data.accounts || data.cloud_accounts || cloudAccounts.value;
    loginFormVisible.value = false;
    loginStep.value = "account";
    cloudSelectionTouched.value = false;
    setCloudPrinterList(data.cloud_printer_cache?.printers || []);
    cloudCache.value = {
      refreshed_at: data.cloud_printer_cache?.refreshed_at || "",
      last_error: data.cloud_printer_cache?.last_error || ""
    };
    setLoginStatus("登录成功，云端打印机列表已记录", "success");
    await loadPrinters();
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "登录失败", "error");
  } finally {
    accountLoading.value = false;
  }
}

async function loadCloudPrinters() {
  accountLoading.value = true;
  try {
    const response = await fetch("/api/cloud/printers");
    const data = (await response.json().catch(() => ({}))) as CloudPrintersResponse;
    if (response.status === 401) {
      redirectToSystemLogin((data as CloudPrintersResponse & { login_url?: string }).login_url);
      return;
    }
    recordResult("读取云端打印机", data, response.ok && data?.ok !== false);
    const hasResponsePrinters = Array.isArray(data.printers);
    if (hasResponsePrinters) {
      setCloudPrinterList(data.printers || [], { preserveExistingEmpty: data?.ok === false, preserveSelection: data?.ok === false });
    }
    cloudCache.value = { refreshed_at: data.refreshed_at || "", last_error: data.last_error || data.error || "" };
    if (!response.ok) {
      throw new Error(apiErrorMessage(data, "读取云端打印机失败"));
    }
    if (data?.ok === false) {
      const fallbackText = data.printers?.length ? "云端刷新失败，继续显示上次记录" : "云端刷新失败";
      const message = apiErrorMessage(data, fallbackText);
      const hasVisibleCache = Boolean((data.printers?.length || 0) || cloudPrinters.value.length);
      setLoginStatus(hasVisibleCache ? `${message}，继续显示上次记录` : message, hasVisibleCache ? "warning" : "error");
      return;
    }
    cloudSelectionTouched.value = false;
    setCloudPrinterList(data.printers || []);
    setLoginStatus(data.refreshed_at ? `云端打印机已同步：${data.refreshed_at}` : "云端打印机已同步", "success");
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "读取云端打印机失败", "error");
  } finally {
    accountLoading.value = false;
  }
}

async function openCloudPrinterDetail(printer: CloudPrinter) {
  cloudDetailPrinter.value = printer;
  cloudRename.value = printer.cloud_name || printer.name || "";
  cloudDetailFirmware.value = null;
  cloudDetailTasks.value = [];
  cloudDetailTaskTotal.value = 0;
  cloudDetailError.value = "";
  cloudCapabilityLoaded.value = false;
  cloudCapabilityError.value = "";
  cloudDeviceInfo.value = null;
  cloudCameraCredentials.value = null;
  cloudNotifications.value = null;
  cloudSlicerSettings.value = null;
  cloudSlicerResources.value = null;
  cloudDetailVisible.value = true;
  await loadCloudPrinterDetail();
}

async function loadCloudPrinterDetail() {
  const printer = cloudDetailPrinter.value;
  if (!printer?.serial || cloudDetailLoading.value) return;
  cloudDetailLoading.value = true;
  cloudDetailError.value = "";
  const serial = encodeURIComponent(printer.serial);
  const [firmwareResult, tasksResult] = await Promise.allSettled([
    fetchJson<{ firmware?: CloudFirmware }>(`/api/cloud/printers/${serial}/firmware`),
    fetchJson<{ total?: number; tasks?: CloudTaskItem[] }>(`/api/cloud/tasks?serial=${serial}&limit=20`)
  ]);
  const errors: string[] = [];
  if (firmwareResult.status === "fulfilled") {
    cloudDetailFirmware.value = firmwareResult.value.firmware || null;
  } else {
    errors.push(`固件：${firmwareResult.reason instanceof Error ? firmwareResult.reason.message : "读取失败"}`);
  }
  if (tasksResult.status === "fulfilled") {
    cloudDetailTasks.value = tasksResult.value.tasks || [];
    cloudDetailTaskTotal.value = Number(tasksResult.value.total || cloudDetailTasks.value.length);
  } else {
    errors.push(`任务：${tasksResult.reason instanceof Error ? tasksResult.reason.message : "读取失败"}`);
  }
  cloudDetailError.value = errors.join("；");
  cloudDetailLoading.value = false;
}

const cloudDeviceInfoEntries = computed(() => {
  const labels: Record<string, string> = {
    dev_id: "设备序列",
    device_id: "设备序列",
    name: "云端名称",
    dev_name: "云端名称",
    dev_model_name: "设备型号",
    dev_product_name: "产品型号",
    model: "设备型号",
    online: "在线状态",
    dev_online: "在线状态",
    print_status: "打印状态",
    nozzle_diameter: "喷嘴口径",
    nozzle_type: "喷嘴类型"
  };
  return Object.entries(cloudDeviceInfo.value || {})
    .filter(([key]) => !["dev_id", "device_id", "serial", "serial_number"].includes(key.toLowerCase()))
    .filter(([, value]) => value === null || ["string", "number", "boolean"].includes(typeof value))
    .filter(([, value]) => value !== "[redacted]" && String(value ?? "").trim() !== "")
    .slice(0, 10)
    .map(([key, value]) => ({ key, label: labels[key] || key, value: cloudPrimitiveLabel(value) }));
});

function cloudPrimitiveLabel(value: unknown) {
  if (typeof value === "boolean") return value ? "是" : "否";
  return String(value ?? "-");
}

function cloudPayloadCount(payload: CloudPayload | null, preferredKeys: string[]) {
  if (!payload) return 0;
  for (const key of preferredKeys) {
    const value = payload[key];
    if (Array.isArray(value)) return value.length;
    if (value && typeof value === "object") return Object.keys(value as Record<string, unknown>).length;
  }
  for (const value of Object.values(payload)) {
    if (Array.isArray(value)) return value.length;
  }
  return 0;
}

function cloudPayloadKeys(payload: CloudPayload | null) {
  const keys = Object.keys(payload || {}).slice(0, 6);
  return keys.length ? keys.join(" · ") : "未返回可展示字段";
}

async function loadCloudCapabilities() {
  const printer = cloudDetailPrinter.value;
  if (!printer?.serial || cloudCapabilityLoading.value) return;
  cloudCapabilityLoading.value = true;
  cloudCapabilityError.value = "";
  const serial = encodeURIComponent(printer.serial);
  const results = await Promise.allSettled([
    fetchJson<{ device_info?: CloudPayload }>(`/api/cloud/printers/${serial}/device-info`),
    fetchJson<{ camera?: CloudCameraCredentialSummary }>(`/api/cloud/printers/${serial}/camera-credentials`),
    fetchJson<{ notifications?: CloudPayload }>("/api/cloud/notifications"),
    fetchJson<{ settings?: CloudPayload }>("/api/cloud/slicer-settings"),
    fetchJson<{ resources?: CloudPayload }>("/api/cloud/slicer-resources")
  ]);
  const labels = ["设备详情", "远程视频凭证", "云通知", "切片设置", "切片资源"];
  const errors: string[] = [];
  results.forEach((result, index) => {
    if (result.status === "rejected") {
      errors.push(`${labels[index]}：${result.reason instanceof Error ? result.reason.message : "读取失败"}`);
    }
  });
  if (results[0].status === "fulfilled") cloudDeviceInfo.value = results[0].value.device_info || null;
  if (results[1].status === "fulfilled") cloudCameraCredentials.value = results[1].value.camera || null;
  if (results[2].status === "fulfilled") cloudNotifications.value = results[2].value.notifications || null;
  if (results[3].status === "fulfilled") cloudSlicerSettings.value = results[3].value.settings || null;
  if (results[4].status === "fulfilled") cloudSlicerResources.value = results[4].value.resources || null;
  cloudCapabilityLoaded.value = true;
  cloudCapabilityError.value = errors.join("；");
  if (errors.length === results.length) ElMessage.error("云端只读能力均读取失败");
  else if (errors.length) ElMessage.warning(`部分云能力读取失败（${errors.length} 项）`);
  else ElMessage.success("云端只读能力已更新");
  cloudCapabilityLoading.value = false;
}

function cloudCameraProbeTitle() {
  const camera = cloudCameraProbeResult.value;
  if (cloudCameraProbeError.value) return "检测失败";
  if (!camera) return "等待检测";
  if (!camera.available) return "暂未发现远程视频入口";
  return camera.has_authkey && camera.has_password ? "云摄像头凭据可用" : "云摄像头凭据不完整";
}

function cloudCameraProbeStatusType() {
  if (cloudCameraProbeError.value) return "error";
  const camera = cloudCameraProbeResult.value;
  if (!camera) return "info";
  if (!camera.available) return "warning";
  return camera.has_authkey && camera.has_password ? "success" : "warning";
}

function cloudCameraProbePrinterName() {
  const printer = cloudCameraProbePrinter.value;
  if (!printer) return "";
  const cloudName = "cloud_name" in printer ? printer.cloud_name : "";
  return cloudName || printer.name || displaySerial(printer.serial || "");
}

function stopCloudCameraStream() {
  cloudCameraProbeStreamUrl.value = "";
  cloudCameraProbeStreamError.value = "";
}

function startCloudCameraStream() {
  const stream = cloudCameraProbeStream.value;
  if (!stream?.playable || !stream.url) {
    cloudCameraProbeStreamError.value = stream?.reason || "当前云视频通道还不可播放";
    return;
  }
  cloudCameraProbeStreamError.value = "";
  const url = new URL(stream.url, window.location.origin);
  url.searchParams.set("t", String(Date.now()));
  cloudCameraProbeStreamUrl.value = url.toString();
}

async function openCloudCameraProbe(printer: DashboardPrinter | CloudPrinter) {
  if (!printer.serial || cloudCameraProbeLoading.value) return;
  const requestSeq = ++cloudCameraProbeRequestSeq;
  cloudCameraProbePrinter.value = printer;
  cloudCameraProbeResult.value = null;
  cloudCameraProbeStream.value = null;
  stopCloudCameraStream();
  cloudCameraProbeError.value = "";
  cloudCameraProbeVisible.value = true;
  cloudCameraProbeLoading.value = true;
  try {
    const serial = encodeURIComponent(printer.serial);
    const data = await fetchJson<{ runtime?: string; camera?: CloudCameraCredentialSummary; stream?: CloudCameraStreamSummary }>(`/api/cloud/printers/${serial}/camera-stream-status`);
    if (requestSeq !== cloudCameraProbeRequestSeq) return;
    cloudCameraProbeResult.value = data.camera || null;
    cloudCameraProbeStream.value = data.stream || null;
  } catch (error) {
    if (requestSeq !== cloudCameraProbeRequestSeq) return;
    cloudCameraProbeError.value = error instanceof Error ? error.message : "云摄像头能力检测失败";
  } finally {
    if (requestSeq === cloudCameraProbeRequestSeq) cloudCameraProbeLoading.value = false;
  }
}

async function openCloudTaskHistory(printer: DashboardPrinter) {
  cloudHistoryPrinter.value = printer;
  cloudHistoryTasks.value = [];
  cloudHistoryTaskTotal.value = 0;
  cloudHistoryPage.value = 1;
  cloudHistoryReprintLoading.value = {};
  cloudHistoryReprintSubmitted.value = {};
  cloudHistoryStatusChecked.value = false;
  cloudHistoryStatusError.value = "";
  cloudHistoryError.value = "";
  cloudHistoryDialogVisible.value = true;
  await refreshCloudHistoryPrinterStatus();
  await loadCloudTaskHistory();
}

function cloudTaskKey(task: CloudTaskItem) {
  return String(task.task_id || "").trim();
}

function cloudMaterials(task?: CloudTaskItem | CloudTaskReprintPreview | null): CloudTaskMaterial[] {
  if (task?.materials?.length) return task.materials;
  return (task && "filaments" in task ? task.filaments || [] : []).map((filament, index) => ({ ...filament, index }));
}

function cloudMaterialLabel(material: CloudTaskMaterial) {
  const weight = Number(material.used_g || 0);
  return [material.type || "未知材质", weight > 0 ? `${Number(weight.toFixed(2))}g` : ""].filter(Boolean).join(" · ");
}

function cloudValidationType(validation?: CloudFilamentValidation) {
  if (validation?.status === "passed") return "success" as const;
  if (validation?.status === "blocked") return "error" as const;
  return "warning" as const;
}

const cloudReprintAMSOptions = computed<AmsOption[]>(() => {
  const options = [...(cloudReprintPreview.value?.ams_options || [])];
  const known = new Set(options.map((option) => amsOptionValue(option)));
  for (const channel of cloudReprintPreview.value?.ams_mapping || []) {
    const value = String(channel);
    if (!known.has(value)) {
      options.push({ raw_id: value, label: `历史通道 ${channel + 1}`, type: "状态待同步" });
      known.add(value);
    }
  }
  return options;
});

function ensureCloudReprintMapping() {
  if (!cloudReprintUseAMS.value) return;
  const required = Math.max(1, cloudMaterials(cloudReprintPreview.value || cloudReprintTask.value).length, cloudReprintPreview.value?.ams_mapping?.length || 0);
  const first = amsOptionValue(cloudReprintAMSOptions.value[0]);
  cloudReprintMapping.value = Array.from({ length: required }, (_, index) => cloudReprintMapping.value[index] || first);
}

const cloudReprintSelectionValidation = computed<CloudFilamentValidation>(() => {
  const materials = cloudMaterials(cloudReprintPreview.value || cloudReprintTask.value);
  if (!materials.length) return { status: "unavailable", blocking: false, summary: "云历史任务没有可校验的材质信息", checks: [] };
  if (!cloudReprintUseAMS.value) {
    const option = cloudReprintPreview.value?.external_option;
    const required = materialTypeKey(materials[0]?.type);
    const actual = materialTypeKey(option?.type);
    if (!actual) return { status: "unavailable", blocking: false, summary: "当前未读取到外挂耗材材质，请人工核对", checks: [] };
    const matched = Boolean(required && required === actual);
    return {
      status: matched ? "passed" : "blocked",
      blocking: !matched,
      summary: matched ? "历史任务材质与当前外挂耗材一致" : `外挂耗材需要 ${required || "未知"}，当前 ${actual}`,
      checks: [{ channel: "external", channel_label: "外挂耗材", required, actual, matched }]
    };
  }
  if (!cloudReprintMapping.value.length || cloudReprintMapping.value.some((value) => value === "")) {
    return { status: "blocked", blocking: true, summary: "请为每种耗材选择 AMS 通道", checks: [] };
  }
  const checks = materials.map((material, index) => {
    const selected = cloudReprintMapping.value[index] || "";
    const option = cloudReprintAMSOptions.value.find((item) => amsOptionValue(item) === selected);
    const required = materialTypeKey(material.type);
    const actual = materialTypeKey(option?.type);
    return {
      channel: selected,
      channel_label: option?.label || `AMS 通道 ${Number(selected) + 1}`,
      required,
      actual,
      matched: Boolean(required && actual && required === actual)
    };
  });
  if (checks.some((check) => check.actual && !check.matched)) {
    const failed = checks.find((check) => check.actual && !check.matched)!;
    return { status: "blocked", blocking: true, summary: `${failed.channel_label} 需要 ${failed.required || "未知"}，当前 ${failed.actual}`, checks };
  }
  if (checks.some((check) => !check.actual)) {
    return { status: "unavailable", blocking: false, summary: "部分通道材质状态未同步，提交前请人工核对", checks };
  }
  return { status: "passed", blocking: false, summary: "所选 AMS 通道材质与历史任务一致", checks };
});

function cloudTaskReprintURL(task: CloudTaskItem) {
  const serial = cloudHistoryPrinter.value?.serial || task.serial || "";
  return `/api/cloud/tasks/${encodeURIComponent(cloudTaskKey(task))}/reprint?serial=${encodeURIComponent(serial)}`;
}

function printerCloudReprintBlockReason(printer?: DashboardPrinter | null) {
  if (printer?.print_block_reason) return printer.print_block_reason;
  if (!cloudHistoryStatusChecked.value) return "正在读取打印机实时状态";
  if (cloudHistoryStatusError.value) return cloudHistoryStatusError.value;
  if (!printer?.online) return "打印机离线，不能再次打印";
  const statusText = [printer.job?.status?.state, printer.job?.status?.label, printer.print_status].filter(Boolean).join(" ").toLowerCase();
  if (printer.job?.active || /running|printing|prepare|pause|paused|打印中|暂停/.test(statusText)) {
    return "打印机当前已有任务或暂停任务，不能重复下发";
  }
  return "";
}

function cloudTaskReprintDisabled(task: CloudTaskItem) {
  const key = cloudTaskKey(task);
  return Boolean(
    !task.reprintable ||
      !cloudHistoryStatusChecked.value ||
      printerCloudReprintBlockReason(cloudHistoryPrinter.value) ||
      cloudHistoryReprintSubmitted.value[key]
  );
}

function cloudTaskReprintTip(task: CloudTaskItem) {
  if (!task.reprintable) return "拓竹云未标记该历史任务可再次打印，或缺少模型/版本/盘号信息";
  return printerCloudReprintBlockReason(cloudHistoryPrinter.value) || "点击后预览参数并进行二次确认";
}

function cloudTaskMakerWorldTip(task: CloudTaskItem) {
  return task.makerworld_export_available ? "导出该历史任务关联的 MakerWorld 工程 3MF" : "该历史任务没有 MakerWorld 工程文件";
}

async function downloadCloudTaskMakerWorld(task: CloudTaskItem) {
  const key = cloudTaskKey(task);
  const serial = cloudHistoryPrinter.value?.serial || task.serial || "";
  if (!key || !serial || !task.makerworld_export_available || cloudHistoryMWExporting.value[key]) return;
  cloudHistoryMWExporting.value = { ...cloudHistoryMWExporting.value, [key]: true };
  try {
    const url = new URL(`/api/cloud/tasks/${encodeURIComponent(key)}/makerworld-3mf`, window.location.origin);
    url.searchParams.set("serial", serial);
    const response = await fetch(url.toString());
    if (response.status === 401) {
      const data = await response.json().catch(() => ({}));
      redirectToSystemLogin(data?.login_url);
      return;
    }
    if (!response.ok) {
      const data = await response.json().catch(() => ({}));
      throw new Error(data.detail || data.error || `导出失败 HTTP ${response.status}`);
    }
    const filename = await downloadResponse(response, `${task.name || key}.mw.3mf`);
    ElMessage.success(`已导出 ${filename}`);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "导出 MW-3MF 失败");
  } finally {
    cloudHistoryMWExporting.value = { ...cloudHistoryMWExporting.value, [key]: false };
  }
}

function openMakerWorldModel(task: CloudTaskItem) {
  const url = String(task.makerworld_url || "").trim();
  if (!url) return;
  const modelId = task.makerworld_model_id || task.model_id || task.design_id || "";
  void ElMessageBox.confirm(
    `将打开 MakerWorld 模型页面${modelId ? ` #${modelId}` : ""}，继续吗？`,
    "打开 MakerWorld",
    { confirmButtonText: "打开", cancelButtonText: "取消", type: "info" }
  )
    .then(() => window.open(url, "_blank", "noopener,noreferrer"))
    .catch(() => undefined);
}

async function refreshCloudHistoryPrinterStatus() {
  if (cloudHistoryPrinter.value?.print_block_reason) return;
  const printer = cloudHistoryPrinter.value;
  if (!printer?.serial) return;
  cloudHistoryStatusChecked.value = false;
  cloudHistoryStatusError.value = "";
  try {
    await fetchJson(`/api/printers/${encodeURIComponent(printer.serial)}/cloud-status`, { method: "POST" });
    const url = new URL("/api/ui/dashboard", window.location.origin);
    url.searchParams.set("group", "__all__");
    const data = await fetchJson<{ printers?: DashboardPrinter[] }>(url.toString());
    const refreshed = (data.printers || []).find((item) => item.serial === printer.serial);
    if (refreshed) {
      const current = printers.value.find((item) => item.serial === printer.serial);
      if (current) Object.assign(current, refreshed);
      Object.assign(printer, refreshed);
      if (cloudHistoryPrinter.value?.serial === printer.serial) Object.assign(cloudHistoryPrinter.value, refreshed);
    }
  } catch (error) {
    cloudHistoryStatusError.value = error instanceof Error ? error.message : "未收到打印机实时状态";
  } finally {
    cloudHistoryStatusChecked.value = true;
  }
}

async function refreshCloudReprintTarget(serial: string) {
  try {
    await fetchJson(`/api/printers/${encodeURIComponent(serial)}/refresh`, { method: "POST" });
    const url = new URL("/api/ui/dashboard", window.location.origin);
    url.searchParams.set("group", "__all__");
    const data = await fetchJson<{ printers?: DashboardPrinter[] }>(url.toString());
    const refreshed = (data.printers || []).find((item) => item.serial === serial);
    if (!refreshed) return;
    const current = printers.value.find((item) => item.serial === serial);
    if (current) Object.assign(current, refreshed);
    if (cloudHistoryPrinter.value?.serial === serial) Object.assign(cloudHistoryPrinter.value, refreshed);
  } catch (error) {
    ElMessage.warning(`云任务已提交，但打印机状态刷新失败：${error instanceof Error ? error.message : "请稍后手动刷新"}`);
  }
}

async function openCloudReprintDialog(task: CloudTaskItem) {
  const key = cloudTaskKey(task);
  const printer = cloudHistoryPrinter.value;
  const blockReason = printerCloudReprintBlockReason(printer);
  if (!key || !printer?.serial || !task.reprintable || blockReason || cloudHistoryReprintLoading.value[key] || cloudHistoryReprintSubmitted.value[key]) {
    if (blockReason) ElMessage.warning(blockReason);
    return;
  }
  cloudHistoryReprintLoading.value = { ...cloudHistoryReprintLoading.value, [key]: true };
  try {
    const previewData = await fetchJson<{ preview?: CloudTaskReprintPreview }>(cloudTaskReprintURL(task));
    const preview = previewData.preview || {};
    cloudReprintTask.value = task;
    cloudReprintPreview.value = preview;
    cloudReprintUseAMS.value = Boolean(preview.use_ams);
    cloudReprintMapping.value = (preview.ams_mapping || []).map((channel) => String(channel));
    cloudReprintBedLeveling.value = false;
    cloudReprintTimelapse.value = false;
    ensureCloudReprintMapping();
    cloudReprintDialogVisible.value = true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "云端历史任务参数读取失败");
  } finally {
    cloudHistoryReprintLoading.value = { ...cloudHistoryReprintLoading.value, [key]: false };
  }
}

async function submitCloudReprint() {
  const task = cloudReprintTask.value;
  const printer = cloudHistoryPrinter.value;
  const key = cloudTaskKey(task || {});
  if (!task || !key || !printer?.serial || cloudReprintSubmitting.value) return;
  const targetStatus = cloudReprintPreview.value?.target_status;
  if (targetStatus && targetStatus.printable === false) {
    ElMessage.error(targetStatus.reason || "当前打印机状态不允许云历史重打");
    return;
  }
  ensureCloudReprintMapping();
  if (cloudReprintSelectionValidation.value.blocking) {
    ElMessage.error(cloudReprintSelectionValidation.value.summary || "当前耗材与历史任务不匹配");
    return;
  }
  const mapping = cloudReprintMapping.value.map((value) => Number(value));
  if (cloudReprintUseAMS.value && mapping.some((value) => !Number.isInteger(value) || value < 0 || value > 15)) {
    ElMessage.warning("请为每种耗材选择有效的 AMS 通道");
    return;
  }
  const options: CloudTaskReprintOptions = {
    use_ams: cloudReprintUseAMS.value,
    ams_mapping: cloudReprintUseAMS.value ? mapping : [],
    bed_leveling: cloudReprintBedLeveling.value,
    timelapse: cloudReprintTimelapse.value
  };
  cloudReprintSubmitting.value = true;
  cloudHistoryReprintLoading.value = { ...cloudHistoryReprintLoading.value, [key]: true };
  try {
    const data = await fetchJson(cloudTaskReprintURL(task), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(options)
    });
    cloudHistoryReprintSubmitted.value = { ...cloudHistoryReprintSubmitted.value, [key]: true };
    cloudReprintDialogVisible.value = false;
    printer.print_status = "PREPARE";
    recordResult("云历史任务再次打印", data);
    ElMessage.success("云端任务已提交，5 秒后刷新该打印机状态");
    window.setTimeout(() => void refreshCloudReprintTarget(printer.serial), 5000);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "云端历史任务提交失败");
  } finally {
    cloudReprintSubmitting.value = false;
    cloudHistoryReprintLoading.value = { ...cloudHistoryReprintLoading.value, [key]: false };
  }
}

async function loadCloudTaskHistory() {
  const printer = cloudHistoryPrinter.value;
  if (!printer?.serial || cloudHistoryLoading.value) return;
  cloudHistoryLoading.value = true;
  cloudHistoryError.value = "";
  try {
    const data = await fetchJson<{ total?: number; tasks?: CloudTaskItem[]; page?: number; page_count?: number }>(
      `/api/cloud/tasks?serial=${encodeURIComponent(printer.serial)}&limit=${cloudHistoryPageSize}&page=${cloudHistoryPage.value}`
    );
    cloudHistoryTasks.value = data.tasks || [];
    cloudHistoryTaskTotal.value = Number(data.total ?? cloudHistoryTasks.value.length);
    const serverPage = Number(data.page || cloudHistoryPage.value);
    if (serverPage && serverPage !== cloudHistoryPage.value) {
      cloudHistoryPage.value = serverPage;
    }
  } catch (error) {
    cloudHistoryError.value = error instanceof Error ? error.message : "读取云任务历史失败";
  } finally {
    cloudHistoryLoading.value = false;
  }
}

async function changeCloudHistoryPage(page: number) {
  if (page === cloudHistoryPage.value || cloudHistoryLoading.value) return;
  cloudHistoryPage.value = page;
  await loadCloudTaskHistory();
}

async function reloadCloudTaskHistoryWithStatus() {
  await refreshCloudHistoryPrinterStatus();
  await loadCloudTaskHistory();
}

async function saveCloudPrinterName() {
  const printer = cloudDetailPrinter.value;
  const name = cloudRename.value.trim();
  if (!printer?.serial || !name) {
    ElMessage.warning("打印机名称不能为空");
    return;
  }
  cloudRenameSaving.value = true;
  try {
    const data = await fetchJson<{ printer?: { serial?: string; name?: string } }>(`/api/cloud/printers/${encodeURIComponent(printer.serial)}/name`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name })
    });
    const savedName = data.printer?.name || name;
    cloudPrinters.value = cloudPrinters.value.map((item) =>
      item.serial === printer.serial ? { ...item, name: savedName, cloud_name: savedName } : item
    );
    cloudDetailPrinter.value = { ...printer, name: savedName, cloud_name: savedName };
    cloudRename.value = savedName;
    if (printer.imported) await loadPrinters();
    ElMessage.success("云端打印机名称已更新");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "云端改名失败");
  } finally {
    cloudRenameSaving.value = false;
  }
}

function cloudTaskStatusLabel(status?: string) {
  const value = String(status || "").trim().toUpperCase();
  const labels: Record<string, string> = {
    FINISH: "已完成",
    FINISHED: "已完成",
    SUCCESS: "成功",
    FAILED: "失败",
    FAILURE: "失败",
    RUNNING: "打印中",
    PAUSE: "已暂停",
    CANCEL: "已取消",
    CANCELED: "已取消"
  };
  return labels[value] || status || "状态未知";
}

function cloudTaskStatusType(status?: string) {
  const value = String(status || "").toUpperCase();
  if (["FINISH", "FINISHED", "SUCCESS"].includes(value)) return "success";
  if (["FAILED", "FAILURE", "CANCEL", "CANCELED"].includes(value)) return "danger";
  if (["RUNNING", "PAUSE"].includes(value)) return "warning";
  return "info";
}

function cloudTaskTime(task: CloudTaskItem) {
  const raw = task.start_time || task.end_time || "";
  if (!raw) return "未记录时间";
  const timestamp = Date.parse(raw);
  return Number.isFinite(timestamp) ? new Date(timestamp).toLocaleString("zh-CN", { hour12: false }) : raw;
}

function toggleCloudSelection(serial: string) {
  cloudSelectionTouched.value = true;
  if (selectedCloudSerials.value.includes(serial)) {
    selectedCloudSerials.value = selectedCloudSerials.value.filter((item) => item !== serial);
  } else {
    selectedCloudSerials.value = [...selectedCloudSerials.value, serial];
  }
}

function toggleAllCloudPrinters() {
  cloudSelectionTouched.value = true;
  const serials = filteredCloudPrinters.value.filter((printer) => !printer.imported).map((printer) => printer.serial);
  const allSelected = serials.length > 0 && serials.every((serial) => selectedCloudSerials.value.includes(serial));
  if (allSelected) {
    selectedCloudSerials.value = selectedCloudSerials.value.filter((serial) => !serials.includes(serial));
  } else {
    selectedCloudSerials.value = Array.from(new Set([...selectedCloudSerials.value, ...serials]));
  }
}

async function importCloudSerials(serials: string[], title: string) {
  if (!serials.length) {
    ElMessage.warning("请选择至少一台打印机");
    return;
  }
  accountLoading.value = true;
  try {
    const data = await fetchJson<{ count?: number }>("/api/cloud/import-selected-printers", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ serials })
    });
    recordResult(title, data);
    ElMessage.success(`已导入 ${data.count || 0} 台打印机`);
    selectedCloudSerials.value = [];
    await loadPrinters();
    await loadCloudAccounts();
    await loadCloudPrinters();
  } catch (error) {
    setLoginStatus(error instanceof Error ? error.message : "导入失败", "error");
  } finally {
    accountLoading.value = false;
  }
}

async function importSelectedPrinters() {
  await importCloudSerials(selectedCloudSerials.value, "导入选中云端打印机");
}

async function importAllCloudPrinters() {
  const serials = cloudPrinters.value.filter((printer) => !printer.imported).map((printer) => printer.serial);
  if (!serials.length) {
    ElMessage.info("没有可导入的云端打印机");
    return;
  }
  await importCloudSerials(serials, "导入全部云端打印机");
}

async function removeCloudPrinterBinding(printer: CloudPrinter) {
  const name = printer.cloud_name || printer.name || displaySerial(printer.serial);
  try {
    await ElMessageBox.confirm(
      `将「${name}」从当前拓竹云账号移除。只解除账号绑定，不会删除云端设备、本地设备记录或历史数据。`,
      "移除打印机",
      { type: "warning", confirmButtonText: "解除绑定", cancelButtonText: "取消" }
    );
    accountLoading.value = true;
    await fetchJson(`/api/cloud/printers/${encodeURIComponent(printer.serial)}/binding`, { method: "DELETE" });
    selectedCloudSerials.value = selectedCloudSerials.value.filter((serial) => serial !== printer.serial);
    ElMessage.success(`${name} 已从当前账号移除`);
    await loadPrinters();
    await loadCloudAccounts();
    await loadCloudPrinters();
  } catch (error) {
    if (error === "cancel" || error === "close") return;
    ElMessage.error(error instanceof Error ? error.message : "移除打印机失败");
  } finally {
    accountLoading.value = false;
  }
}

async function loadPrinterDebugSettings() {
  try {
    const data = await fetchJson<{ enabled?: boolean }>("/api/printer-debug/settings");
    printerDebugEnabled.value = Boolean(data.enabled);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取打印机诊断配置失败");
  }
}

async function savePrinterDebugEnabled(enabled: boolean | string | number) {
  if (printerDebugSaving.value) return;
  printerDebugSaving.value = true;
  try {
    const data = await fetchJson<{ enabled?: boolean }>("/api/printer-debug/settings", {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ enabled: Boolean(enabled) })
    });
    printerDebugEnabled.value = Boolean(data.enabled);
    ElMessage.success(data.enabled ? "打印机诊断已开启" : "打印机诊断已关闭");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存诊断配置失败");
  } finally { printerDebugSaving.value = false; }
}

async function loadPrinterDebugLogs(serial: string) {
  printerDebugSerial.value = serial;
  printerDebugLoading.value = true;
  try {
    const data = await fetchJson<{ logs?: Record<string, unknown>[] }>(`/api/printer-debug/printers/${encodeURIComponent(serial)}?limit=3000`);
    printerDebugLogs.value = data.logs || [];
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取诊断日志失败");
  } finally { printerDebugLoading.value = false; }
}

async function copyPrinterDebugLogs() {
  try {
    await navigator.clipboard.writeText(JSON.stringify({ serial: printerDebugSerial.value, logs: printerDebugLogs.value }, null, 2));
    ElMessage.success("设备诊断 JSON 已复制");
  } catch { ElMessage.error("复制失败，请检查浏览器剪贴板权限"); }
}

async function addManualPrinter() {
  const serial = manualForm.value.serial.trim();
  const host = manualForm.value.host.trim();
  const accessCode = manualForm.value.access_code.trim();
  if (!serial || !host || !accessCode) {
    ElMessage.warning("请填写 Serial、IP 和 Access Code");
    return;
  }
  manualSaving.value = true;
  try {
    const body = new FormData();
    body.append("name", manualForm.value.name.trim() || serial);
    body.append("serial", serial);
    body.append("model", manualForm.value.model.trim() || "P1S");
    body.append("machine_group", manualForm.value.machine_group.trim() || "未分组");
    body.append("host", host);
    body.append("access_code", accessCode);
    const data = await fetchJson("/api/printers/manual", { method: "POST", body });
    recordResult("手动添加打印机", data);
    ElMessage.success("打印机已手动添加");
    manualForm.value = { name: "", serial: "", model: "P1S", machine_group: "未分组", host: "", access_code: "" };
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "添加失败");
  } finally {
    manualSaving.value = false;
  }
}

function defaultStorageState(source: "cache" | "sd" = "cache"): StoragePanelState {
  return {
    source,
    files: [],
    loading: false,
    last_read_at: "",
    last_error: "",
    next_offset: 0,
    has_more: false,
    ams_options: []
  };
}

function storageState(serial: string) {
  return storagePanels.value[serial] || defaultStorageState();
}

function storageSourceLabel(source: "cache" | "sd") {
  return source === "sd" ? "SD 其他目录" : "Cache 缓存";
}

function storagePanelSummary(printer: DashboardPrinter) {
  const state = storageState(printer.serial);
  const count = state.files.length;
  const source = storageSourceLabel(state.source);
  if (state.loading) return `${source} · 正在读取`;
  return `${source} · 已展示 ${count} 个${state.has_more ? " · 可继续加载" : ""}`;
}

function storageCollapsedSummary(printer: DashboardPrinter) {
  const state = storageState(printer.serial);
  const source = storageSourceLabel(state.source);
  if (state.loading) return `${source} · 正在读取`;
  return `${source} · 已展示 ${state.files.length} 个`;
}

function seedStoragePanels(nextPrinters: DashboardPrinter[]) {
  const nextPanels = { ...storagePanels.value };
  let changed = false;
  nextPrinters.forEach((printer) => {
    if (!printer.storage_enabled || nextPanels[printer.serial]) return;
    const cache = printer.storage_cache;
    const files = Array.isArray(cache?.files) ? cache.files : [];
    if (!files.length && !cache?.last_error && !cache?.last_read_at) return;
    nextPanels[printer.serial] = {
      source: "cache",
      files: files.slice(0, 12),
      loading: false,
      last_read_at: cache?.last_read_at || "",
      last_error: cache?.last_error || "",
      next_offset: Math.min(files.length, 12),
      has_more: files.length > 12,
      ams_options: printer.storage_context?.ams_options || []
    };
    changed = true;
  });
  if (changed) {
    storagePanels.value = nextPanels;
  }
}

async function loadStorageFiles(printer: DashboardPrinter, options: { source?: "cache" | "sd"; append?: boolean; force?: boolean } = {}) {
  if (!printer.storage_enabled) {
    ElMessage.warning("打印机离线或本地 MQTT 未连接，已跳过存储卡读取");
    return;
  }
  const current = storageState(printer.serial);
  const source = options.source || current.source || "cache";
  const append = Boolean(options.append);
  const offset = append ? current.next_offset || current.files.length : 0;
  const requestKey = `${printer.serial}:${source}:${append ? "append" : "replace"}:${offset}:${options.force ? "force" : "normal"}`;
  if (storageLoadInFlight.has(requestKey)) return;
  storageLoadInFlight.add(requestKey);
  storagePanels.value = {
    ...storagePanels.value,
    [printer.serial]: { ...current, source, loading: true }
  };
  try {
    const url = new URL(`/api/printers/${printer.serial}/storage-files`, window.location.origin);
    url.searchParams.set("source", source);
    url.searchParams.set("offset", String(offset));
    url.searchParams.set("limit", "12");
    if (options.force) url.searchParams.set("force", "1");
    const data = await fetchJson<{
      files?: StorageFile[];
      last_read_at?: string;
      last_error?: string;
      next_offset?: number;
      has_more?: boolean;
      ams_options?: StoragePanelState["ams_options"];
    }>(url.toString());
    recordResult(`读取存储卡模型 ${printerDisplayName(printer)}`, data);
    storagePanels.value = {
      ...storagePanels.value,
      [printer.serial]: {
        source,
        files: append ? [...current.files, ...(data.files || [])] : data.files || [],
        loading: false,
        last_read_at: data.last_read_at || "",
        last_error: data.last_error || "",
        next_offset: Number(data.next_offset || 0),
        has_more: Boolean(data.has_more),
        ams_options: data.ams_options || []
      }
    };
  } catch (error) {
    storagePanels.value = {
      ...storagePanels.value,
      [printer.serial]: { ...current, source, loading: false, last_error: error instanceof Error ? error.message : "读取失败" }
    };
    ElMessage.error(error instanceof Error ? error.message : "读取存储卡模型失败");
  } finally {
    storageLoadInFlight.delete(requestKey);
  }
}

function storageThumbnail(printer: DashboardPrinter, file: StorageFile) {
  if (file.thumbnail_url) return file.thumbnail_url;
  const url = new URL(`/api/printers/${printer.serial}/storage-thumbnail`, window.location.origin);
  url.searchParams.set("path", file.path || "");
  return `${url.pathname}${url.search}`;
}

function storageNozzleMatchState(printer: DashboardPrinter, file: StorageFile) {
  const required = Number(file.nozzle?.diameter || 0);
  const current = Number(printer.nozzle?.diameter || 0);
  if (!file.nozzle?.known || !required || !current) {
    return { type: "warning" as const, label: "需核对口径", blocking: false };
  }
  if (Math.abs(required - current) > 0.01) {
    return { type: "danger" as const, label: `口径不匹配：需 ${required}mm / 当前 ${current}mm`, blocking: true };
  }
  return { type: "success" as const, label: "口径匹配", blocking: false };
}

function materialTypeKey(value?: string) {
  return String(value || "").trim().toUpperCase();
}

function storageFileMaterialTypes(file: StorageFile) {
  return Array.from(new Set((file.filaments || []).map((filament) => materialTypeKey(filament.type)).filter(Boolean)));
}

function printerMaterialTypes(printer: DashboardPrinter) {
  const values = new Set<string>();
  (storageState(printer.serial).ams_options || []).forEach((option) => {
    const key = materialTypeKey(option.type);
    if (key) values.add(key);
  });
  (printer.ams_units || []).forEach((ams) => {
    (ams.trays || []).forEach((tray) => {
      const key = materialTypeKey(tray.type);
      if (key) values.add(key);
    });
  });
  const externalKey = materialTypeKey(printer.external_spool?.type);
  if (externalKey) values.add(externalKey);
  return values;
}

function storagePrintMatchState(printer: DashboardPrinter, file: StorageFile) {
  if (printer.print_block_reason) return { type: "warning" as const, label: "该机型暂不支持发起打印", blocking: true };
  const nozzle = storageNozzleMatchState(printer, file);
  if (nozzle.blocking) {
    return { type: "danger" as const, label: nozzle.label, blocking: true };
  }
  const requiredMaterials = storageFileMaterialTypes(file);
  const availableMaterials = printerMaterialTypes(printer);
  const materialMatched = requiredMaterials.length > 0 && requiredMaterials.every((material) => availableMaterials.has(material));
  if (nozzle.type === "success" && materialMatched) {
    return { type: "success" as const, label: "喷嘴口径、材质类型匹配", blocking: false };
  }
  if (!requiredMaterials.length) {
    return { type: nozzle.type, label: `${nozzle.label} · 材质待核对`, blocking: false };
  }
  if (!availableMaterials.size) {
    return { type: "warning" as const, label: `${nozzle.label} · 材质待选择`, blocking: false };
  }
  const missing = requiredMaterials.filter((material) => !availableMaterials.has(material));
  if (missing.length) {
    return { type: "warning" as const, label: `${nozzle.label} · 缺少 ${missing.join("/")}`, blocking: false };
  }
  return { type: "success" as const, label: `${nozzle.label} · 材质类型匹配`, blocking: false };
}

function storageFileCanPrint(printer: DashboardPrinter, file: StorageFile) {
  return !printer.print_block_reason && Boolean(file.printable) && !storageNozzleMatchState(printer, file).blocking;
}

function plateNumberFromGcode(value?: string) {
  const match = String(value || "").match(/plate_(\d+)\.gcode/i);
  const plate = match ? Number.parseInt(match[1], 10) : 1;
  return Number.isFinite(plate) && plate > 0 ? plate : 1;
}

function plateNumberLabel(value?: string) {
  return `第 ${plateNumberFromGcode(value)} 盘`;
}

function filamentTooltip(filament: PrintFilament) {
  return [filament.type, filament.name, filament.preset, filament.brand].filter(Boolean).join(" · ") || "未知耗材预设";
}

function filamentDisplayLabel(filament: PrintFilament, index: number) {
  const name = filament.preset || filament.name || filament.brand || "";
  return [`耗材 ${index + 1}`, filament.type || "未知材质", name].filter(Boolean).join(" · ");
}

function activeFilamentChannel(printer: DashboardPrinter) {
  for (const ams of printer.ams_units || []) {
    const tray = (ams.trays || []).find((item) => item.active);
    if (tray) {
      const channel = tray.id || tray.raw_id || "-";
      return `耗材通道 AMS ${channel} 使用中`;
    }
  }
  if (printer.external_spool?.active) {
    return "耗材通道 外挂耗材 使用中";
  }
  return "";
}

async function uploadStorageFile(printer: DashboardPrinter, raw?: File) {
  if (!raw) return;
  if (!isThreeMfFile(raw)) {
    ElMessage.warning("请选择 .3mf 或 .gcode.3mf 文件");
    return;
  }
  const key = printer.serial;
  storageUploading.value = { ...storageUploading.value, [key]: true };
  try {
    const body = new FormData();
    body.append("model_file", raw);
    const data = await fetchJson(`/api/printers/${printer.serial}/storage-upload`, { method: "POST", body });
    recordResult("上传存储卡模型", data);
    ElMessage.success("模型已上传到存储卡 cache");
    await loadStorageFiles(printer, { source: "cache", force: true });
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "上传失败");
  } finally {
    storageUploading.value = { ...storageUploading.value, [key]: false };
  }
}

function storageExportKey(printer: DashboardPrinter, file: StorageFile) {
  return `${printer.serial}:${file.path || file.name || "model"}`;
}

async function downloadStorageFile(printer: DashboardPrinter, file: StorageFile) {
  const key = storageExportKey(printer, file);
  storageExporting.value = { ...storageExporting.value, [key]: true };
  try {
    const url = new URL(`/api/printers/${printer.serial}/storage-download`, window.location.origin);
    url.searchParams.set("path", file.path || "");
    const response = await fetch(url.toString());
    if (response.status === 401) {
      const data = await response.json().catch(() => ({}));
      redirectToSystemLogin(data?.login_url);
      return;
    }
    if (!response.ok) {
      const data = await response.json().catch(() => ({}));
      throw new Error(apiErrorMessage(data, "下载 3MF 文件失败"));
    }
    const filename = await downloadResponse(response, file.name || "model.3mf");
    recordResult("下载存储卡 3MF", { ok: true, serial: printer.serial, path: file.path, filename });
    ElMessage.success("3MF 文件已开始下载");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "下载 3MF 文件失败");
  } finally {
    storageExporting.value = { ...storageExporting.value, [key]: false };
  }
}

async function importStorageFileToLibrary(printer: DashboardPrinter, file: StorageFile) {
  const key = storageExportKey(printer, file);
  storageExporting.value = { ...storageExporting.value, [key]: true };
  try {
    const data = await fetchJson<{ duplicate?: boolean; model_id?: number; version_id?: number; model_name?: string }>(
      `/api/printers/${printer.serial}/storage-import-model`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: file.path })
      }
    );
    recordResult("导出存储卡模型到模型库", data);
    ElMessage.success(data.duplicate ? "模型库已存在相同版本，已为你打开" : "已导出到模型库");
    await loadModels();
    selectView("models");
    if (data.model_id) await openModelDetail(Number(data.model_id));
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "导出到模型库失败");
  } finally {
    storageExporting.value = { ...storageExporting.value, [key]: false };
  }
}

function handleStorageExport(command: string, printer: DashboardPrinter, file: StorageFile) {
  if (command === "library") {
    void importStorageFileToLibrary(printer, file);
    return;
  }
  void downloadStorageFile(printer, file);
}

async function deleteStorageFile(printer: DashboardPrinter, file: StorageFile) {
  if (!file.path) return;
  try {
    await ElMessageBox.confirm(`确认删除「${file.name || file.path}」？`, "删除存储卡模型", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消"
    });
    const body = new FormData();
    body.append("path", file.path);
    const data = await fetchJson(`/api/printers/${printer.serial}/storage-delete`, { method: "POST", body });
    recordResult("删除存储卡模型", data);
    ElMessage.success("模型已删除");
    await loadStorageFiles(printer, { source: "cache", force: true });
  } catch (error) {
    if (error !== "cancel") {
      ElMessage.error(error instanceof Error ? error.message : "删除失败");
    }
  }
}

function openStoragePrintDialog(printer: DashboardPrinter, file: StorageFile) {
  if (printer.print_block_reason) return ElMessage.warning(printer.print_block_reason);
  activeStoragePrinter.value = printer;
  activeStorageFile.value = file;
  storagePrintMappings.value = defaultAmsMappings(file.filaments?.length || 0, storageFilamentOptions());
  storagePrintForm.value = {
    plate: plateNumberFromGcode(file.plate_gcode),
    bed_leveling: true,
    flow_cali: false,
    vibration_cali: false,
    timelapse: false,
    use_ams: Boolean(file.filaments?.length),
    print_transport: "auto"
  };
  sanitizeStoragePrintOptions();
  storagePrintDialogVisible.value = true;
}

async function submitStoragePrint() {
  if (!activeStoragePrinter.value || !activeStorageFile.value?.path) return;
  if (activeStoragePrinter.value.print_block_reason) return ElMessage.warning(activeStoragePrinter.value.print_block_reason);
  sanitizeStoragePrintOptions();
  const printer = activeStoragePrinter.value;
  const file = activeStorageFile.value;
  if (storagePrintForm.value.use_ams && file.filaments?.length) {
    const requiredCount = file.filaments.length;
    if (storagePrintMappings.value.length < requiredCount || storagePrintMappings.value.slice(0, requiredCount).some((value) => !value)) {
      ElMessage.warning("请为每个模型耗材选择耗材通道");
      return;
    }
  }
  const body = new FormData();
  body.append("path", file.path || "");
  body.append("plate", String(storagePrintForm.value.plate || 1));
  body.append("print_transport", storagePrintForm.value.print_transport);
  body.append("bed_leveling", String(storagePrintForm.value.bed_leveling));
  body.append("flow_cali", String(storagePrintForm.value.flow_cali));
  body.append("vibration_cali", String(storagePrintForm.value.vibration_cali));
  body.append("timelapse", String(storagePrintForm.value.timelapse));
  body.append("use_ams", String(storagePrintForm.value.use_ams));
  storagePrintMappings.value.slice(0, file.filaments?.length || 0).filter(Boolean).forEach((value) => body.append("ams_mapping", value));
  try {
    await ElMessageBox.confirm(`确认在「${printerDisplayName(printer)}」打印「${file.name || file.path}」？`, "开始打印", {
      type: "warning",
      confirmButtonText: "开始打印",
      cancelButtonText: "取消"
    });
  } catch {
    return;
  }
  const key = actionKey(printer, "storage-print");
  setActionLoading(key, true);
  try {
    const data = await fetchJson(`/api/printers/${printer.serial}/print-storage-file`, { method: "POST", body });
    recordResult("存储卡模型打印", data);
    ElMessage.success("打印命令已发起");
    storagePrintDialogVisible.value = false;
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "打印失败");
  } finally {
    setActionLoading(key, false);
  }
}

async function analyzePrinterSnapshot(printer: DashboardPrinter) {
  const key = actionKey(printer, "ai");
  setActionLoading(key, true);
  try {
    const data = await fetchJson<{ ok?: boolean; message?: string; result?: { message?: string; status?: string } }>(`/api/printers/${printer.serial}/ai/analyze`, { method: "POST" });
    recordResult("AI 快照分析", data);
    ElMessage.success(data.result?.message || data.message || "AI 快照分析完成");
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "AI 快照分析失败");
  } finally {
    setActionLoading(key, false);
  }
}

async function loadCameraStatus() {
  loadingCameras.value = true;
  try {
    const data = await fetchJson<{ cameras?: CameraStatus[] }>("/api/cameras/status");
    cameraStatuses.value = data.cameras || [];
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取摄像头状态失败");
  } finally {
    loadingCameras.value = false;
  }
}

function openOrderDialog() {
  orderSerials.value = printers.value.map((printer) => printer.serial);
  orderDialogVisible.value = true;
}

function openGroupDialog(printer: DashboardPrinter) {
  activePrinter.value = printer;
  groupForm.value = { machine_group: printer.machine_group || "未分组" };
  groupDialogVisible.value = true;
}

function openBedTypeDialog(printer: DashboardPrinter) {
  activePrinter.value = printer;
  bedTypeForm.value = { bed_type: bedTypeCanonical(printer.bed_type) };
  bedTypeDialogVisible.value = true;
}

async function savePrinterBedType() {
  if (!activePrinter.value || bedTypeSaving.value) return;
  const printer = activePrinter.value;
  bedTypeSaving.value = true;
  try {
    const body = new FormData();
    body.append("bed_type", bedTypeForm.value.bed_type || "");
    const data = await fetchJson<{ bed_type?: string }>(`/api/printers/${printer.serial}/bed-type`, { method: "POST", body });
    printer.bed_type = data.bed_type || "";
    recordResult("修改打印板类型", data);
    ElMessage.success(data.bed_type ? `打印板已更新为${bedTypeLabel(data.bed_type)}` : "已清除打印板类型");
    bedTypeDialogVisible.value = false;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存打印板类型失败");
  } finally {
    bedTypeSaving.value = false;
  }
}

function groupInputValueFromEvent(event: KeyboardEvent) {
  const target = event.target as HTMLInputElement | null;
  if (target?.value?.trim()) return target.value.trim();
  const root = event.currentTarget as HTMLElement | null;
  const input = root?.querySelector("input");
  return input?.value?.trim() || "";
}

async function savePrinterGroupFromEnter(event: KeyboardEvent) {
  if (groupSaving.value) return;
  const typedGroup = groupInputValueFromEvent(event);
  if (typedGroup) {
    groupForm.value.machine_group = typedGroup;
  }
  await savePrinterGroup();
}

async function savePrinterGroup() {
  if (!activePrinter.value || groupSaving.value) return;
  const printer = activePrinter.value;
  groupSaving.value = true;
  try {
    const body = new FormData();
    body.append("machine_group", groupForm.value.machine_group.trim() || "未分组");
    const data = await fetchJson(`/api/printers/${printer.serial}/group`, { method: "POST", body });
    recordResult("修改打印机分组", data);
    ElMessage.success("打印机分组已保存");
    groupDialogVisible.value = false;
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存分组失败");
  } finally {
    groupSaving.value = false;
  }
}

function orderedPrinter(serial: string) {
  return printers.value.find((printer) => printer.serial === serial);
}

function moveOrder(index: number, direction: -1 | 1) {
  const target = index + direction;
  if (target < 0 || target >= orderSerials.value.length) return;
  const next = [...orderSerials.value];
  const current = next[index];
  next[index] = next[target];
  next[target] = current;
  orderSerials.value = next;
}

function startOrderDrag(serial: string) {
  draggingOrderSerial.value = serial;
}

function dropOrder(targetSerial: string) {
  const sourceSerial = draggingOrderSerial.value;
  draggingOrderSerial.value = "";
  if (!sourceSerial || sourceSerial === targetSerial) return;
  const next = [...orderSerials.value];
  const sourceIndex = next.indexOf(sourceSerial);
  const targetIndex = next.indexOf(targetSerial);
  if (sourceIndex < 0 || targetIndex < 0) return;
  next.splice(sourceIndex, 1);
  next.splice(targetIndex, 0, sourceSerial);
  orderSerials.value = next;
}

async function savePrinterOrder() {
  orderSaving.value = true;
  try {
    const data = await fetchJson("/api/printers/order", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(orderSerials.value)
    });
    recordResult("保存打印机排序", data);
    ElMessage.success("打印机排序已保存");
    orderDialogVisible.value = false;
    await loadPrinters();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存排序失败");
  } finally {
    orderSaving.value = false;
  }
}

const slicerSummary = computed(() => {
  const active = slicerDrafts.value.filter((draft) => draft.status !== "deleted").length;
  const plates = slicerDrafts.value.reduce((sum, draft) => sum + Number(draft.plate_count || 0), 0);
  const succeeded = slicerJobs.value.filter((job) => job.status === "succeeded").length;
  return { active, plates, succeeded };
});

const recentSlicerJobs = computed(() => {
  return [...slicerJobs.value]
    .sort((left, right) => String(right.created_at || "").localeCompare(String(left.created_at || "")) || Number(right.id || 0) - Number(left.id || 0));
});

const visibleRecentSlicerJobs = computed(() => recentSlicerJobs.value.slice(0, slicerRecentJobsVisibleCount.value));

function loadMoreRecentSlicerJobs(event: Event) {
  const target = event.currentTarget as HTMLElement;
  if (target.scrollTop + target.clientHeight < target.scrollHeight - 32) return;
  slicerRecentJobsVisibleCount.value = Math.min(
    recentSlicerJobs.value.length,
    slicerRecentJobsVisibleCount.value + SLICER_RECENT_JOBS_PAGE_SIZE
  );
}

type SlicerInstanceRecord = {
  id: string;
  name?: string;
  object_ref?: string;
  source_id?: string;
  plate_id?: string;
  filament_index?: number;
  transform?: {
    position?: number[];
    rotation?: number[];
    scale?: number[];
  };
};

const slicerPlates = computed(() => {
  const plates = activeSlicerManifest.value?.plates;
  return Array.isArray(plates) ? plates : [];
});

const slicerInstances = computed<Record<string, SlicerInstanceRecord>>(() => {
  const instances = activeSlicerManifest.value?.instances;
  return instances && typeof instances === "object" ? (instances as Record<string, SlicerInstanceRecord>) : {};
});

const slicerContextInstance = computed<SlicerInstanceRecord | null>(() => {
  const instanceId = slicerInstanceContextMenu.value.instanceId;
  return instanceId ? slicerInstances.value[instanceId] || null : null;
});

const selectedSlicerInstance = computed<SlicerInstanceRecord | null>(() => {
  if (!selectedSlicerInstanceId.value) return null;
  return slicerInstances.value[selectedSlicerInstanceId.value] || null;
});

const currentPlateInstances = computed(() => {
  return Object.entries(slicerInstances.value)
    .map(([id, value]) => ({ ...value, id }))
    .filter((item) => String(item.plate_id || "") === selectedSlicerPlateId.value);
});

const slicerPlateDimensions = computed(() => {
  const plate = slicerPlates.value.find((item: Record<string, any>) => String(item.id || "") === selectedSlicerPlateId.value) || {};
  const volume = activeSlicerManifest.value?.build_volume || {};
  const positive = (value: unknown, fallback: number) => {
    const parsed = Number(value);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
  };
  return {
    width: positive(plate.width ?? volume.width, 256),
    depth: positive(plate.depth ?? volume.depth, 256),
    height: positive(volume.height, 256)
  };
});

type SlicerPoint = [number, number];
type SlicerBounds2D = { minX: number; maxX: number; minY: number; maxY: number };

function slicerAreaPoints(value: unknown): SlicerPoint[] {
  if (!Array.isArray(value)) return [];
  return value.map((item) => {
    if (Array.isArray(item) && item.length >= 2) {
      const x = Number(item[0]);
      const y = Number(item[1]);
      return Number.isFinite(x) && Number.isFinite(y) ? [x, y] as SlicerPoint : null;
    }
    const parts = String(item || "").toLowerCase().split("x", 2).map(Number);
    return parts.length === 2 && parts.every(Number.isFinite) ? [parts[0], parts[1]] as SlicerPoint : null;
  }).filter((item): item is SlicerPoint => Boolean(item));
}

const slicerPrintableRegion = computed(() => {
  const volume = activeSlicerManifest.value?.build_volume || {};
  const width = slicerPlateDimensions.value.width;
  const depth = slicerPlateDimensions.value.depth;
  const centerValue = Array.isArray(volume.center) ? volume.center : [];
  const centerX = Number.isFinite(Number(centerValue[0])) ? Number(centerValue[0]) : width / 2;
  const centerY = Number.isFinite(Number(centerValue[1])) ? Number(centerValue[1]) : depth / 2;
  const sourceOuter = slicerAreaPoints(volume.printable_area);
  const outer = (sourceOuter.length >= 3 ? sourceOuter : [[0, 0], [width, 0], [width, depth], [0, depth]] as SlicerPoint[])
    .map(([x, y]) => [x - centerX, y - centerY] as SlicerPoint);
  const exclude = slicerAreaPoints(volume.bed_exclude_area).map(([x, y]) => [x - centerX, y - centerY] as SlicerPoint);
  const xs = outer.map((point) => point[0]);
  const ys = outer.map((point) => point[1]);
  return {
    outer,
    exclude,
    minX: Math.min(...xs),
    maxX: Math.max(...xs),
    minY: Math.min(...ys),
    maxY: Math.max(...ys)
  };
});

function pointOnSlicerSegment(point: SlicerPoint, start: SlicerPoint, end: SlicerPoint, tolerance = 0.001) {
  const cross = (point[1] - start[1]) * (end[0] - start[0]) - (point[0] - start[0]) * (end[1] - start[1]);
  if (Math.abs(cross) > tolerance) return false;
  return point[0] >= Math.min(start[0], end[0]) - tolerance
    && point[0] <= Math.max(start[0], end[0]) + tolerance
    && point[1] >= Math.min(start[1], end[1]) - tolerance
    && point[1] <= Math.max(start[1], end[1]) + tolerance;
}

function pointInSlicerPolygon(point: SlicerPoint, polygon: SlicerPoint[]) {
  if (polygon.length < 3) return false;
  let inside = false;
  for (let index = 0, previous = polygon.length - 1; index < polygon.length; previous = index, index += 1) {
    const start = polygon[previous];
    const end = polygon[index];
    if (pointOnSlicerSegment(point, start, end)) return true;
    if ((start[1] > point[1]) !== (end[1] > point[1])) {
      const intersectionX = ((end[0] - start[0]) * (point[1] - start[1])) / (end[1] - start[1]) + start[0];
      if (point[0] < intersectionX) inside = !inside;
    }
  }
  return inside;
}

function slicerOrientation(start: SlicerPoint, end: SlicerPoint, point: SlicerPoint) {
  return (end[0] - start[0]) * (point[1] - start[1]) - (end[1] - start[1]) * (point[0] - start[0]);
}

function slicerSegmentsIntersect(a: SlicerPoint, b: SlicerPoint, c: SlicerPoint, d: SlicerPoint) {
  const abC = slicerOrientation(a, b, c);
  const abD = slicerOrientation(a, b, d);
  const cdA = slicerOrientation(c, d, a);
  const cdB = slicerOrientation(c, d, b);
  if (((abC > 0 && abD < 0) || (abC < 0 && abD > 0)) && ((cdA > 0 && cdB < 0) || (cdA < 0 && cdB > 0))) return true;
  return pointOnSlicerSegment(c, a, b) || pointOnSlicerSegment(d, a, b) || pointOnSlicerSegment(a, c, d) || pointOnSlicerSegment(b, c, d);
}

function slicerBoundsCorners(bounds: SlicerBounds2D): SlicerPoint[] {
  return [
    [bounds.minX, bounds.minY],
    [bounds.maxX, bounds.minY],
    [bounds.maxX, bounds.maxY],
    [bounds.minX, bounds.maxY]
  ];
}

function slicerBoundsIntersectsPolygon(bounds: SlicerBounds2D, polygon: SlicerPoint[]) {
  if (polygon.length < 3) return false;
  const corners = slicerBoundsCorners(bounds);
  if (corners.some((point) => pointInSlicerPolygon(point, polygon))) return true;
  if (polygon.some(([x, y]) => x >= bounds.minX && x <= bounds.maxX && y >= bounds.minY && y <= bounds.maxY)) return true;
  for (let left = 0; left < corners.length; left += 1) {
    const right = (left + 1) % corners.length;
    for (let index = 0; index < polygon.length; index += 1) {
      if (slicerSegmentsIntersect(corners[left], corners[right], polygon[index], polygon[(index + 1) % polygon.length])) return true;
    }
  }
  return false;
}

function slicerBoundsWithinPrintableRegion(bounds: SlicerBounds2D, clearance = 0) {
  const expanded = {
    minX: bounds.minX - clearance,
    maxX: bounds.maxX + clearance,
    minY: bounds.minY - clearance,
    maxY: bounds.maxY + clearance
  };
  const corners = slicerBoundsCorners(expanded);
  if (!corners.every((point) => pointInSlicerPolygon(point, slicerPrintableRegion.value.outer))) return false;
  const sampleStep = 2;
  for (let index = 0; index < corners.length; index += 1) {
    const start = corners[index];
    const end = corners[(index + 1) % corners.length];
    const distance = Math.hypot(end[0] - start[0], end[1] - start[1]);
    const samples = Math.max(1, Math.ceil(distance / sampleStep));
    for (let sample = 1; sample < samples; sample += 1) {
      const ratio = sample / samples;
      const point: SlicerPoint = [start[0] + (end[0] - start[0]) * ratio, start[1] + (end[1] - start[1]) * ratio];
      if (!pointInSlicerPolygon(point, slicerPrintableRegion.value.outer)) return false;
    }
  }
  return !slicerBoundsIntersectsPolygon(expanded, slicerPrintableRegion.value.exclude);
}

const slicerLayoutValidation = computed(() => {
  const items = currentPlateInstances.value;
  if (!items.length) return { state: "empty", label: "当前盘为空", issues: [] as SlicerLayoutIssue[], missing: [] as string[] };
  const missing = items.filter((item) => !slicerInstanceBounds.value[item.id]).map((item) => item.id);
  if (missing.length) return { state: "pending", label: `解析边界 ${items.length - missing.length}/${items.length}`, issues: [] as SlicerLayoutIssue[], missing };
  const issues: SlicerLayoutIssue[] = [];
  const tolerance = 0.2;
  for (const item of items) {
    const bounds = slicerInstanceBounds.value[item.id];
    const name = slicerInstanceName(item);
    if (!slicerBoundsWithinPrintableRegion({ minX: bounds.minX, maxX: bounds.maxX, minY: bounds.minY, maxY: bounds.maxY })) {
      issues.push({ kind: "bounds", instanceId: item.id, message: `${name} 超出可打印区域，请重新摆放` });
    }
    if (bounds.minZ < -tolerance) issues.push({ kind: "height", instanceId: item.id, message: `${name} 低于打印板平面` });
    if (bounds.maxZ > slicerPlateDimensions.value.height + tolerance) issues.push({ kind: "height", instanceId: item.id, message: `${name} 超出打印高度` });
  }
  for (let leftIndex = 0; leftIndex < items.length; leftIndex += 1) {
    for (let rightIndex = leftIndex + 1; rightIndex < items.length; rightIndex += 1) {
      const left = items[leftIndex];
      const right = items[rightIndex];
      const leftBounds = slicerInstanceBounds.value[left.id];
      const rightBounds = slicerInstanceBounds.value[right.id];
      const overlapX = Math.min(leftBounds.maxX, rightBounds.maxX) - Math.max(leftBounds.minX, rightBounds.minX);
      const overlapY = Math.min(leftBounds.maxY, rightBounds.maxY) - Math.max(leftBounds.minY, rightBounds.minY);
      if (overlapX > tolerance && overlapY > tolerance) {
        issues.push({
          kind: "overlap",
          instanceId: left.id,
          message: `${slicerInstanceName(left)} 与 ${slicerInstanceName(right)} 的外接边界相交，请确认模型实体；仍可交由切片器校验`
        });
      }
    }
  }
  return {
    state: issues.length ? "warning" : "ready",
    label: issues.length ? `${issues[0].message}${issues.length > 1 ? `（另有 ${issues.length - 1} 项）` : ""}` : `${items.length} 个模型可切片`,
    issues,
    missing
  };
});

const invalidSlicerInstanceIds = computed(() => Array.from(new Set(
  slicerLayoutValidation.value.issues.filter((issue) => issue.kind !== "overlap").map((issue) => issue.instanceId).filter(Boolean) as string[]
)));

const stagingInstances = computed(() => {
  return Object.entries(slicerInstances.value)
    .map(([id, value]) => ({ ...value, id }))
    .filter((item) => !String(item.plate_id || ""));
});

function slicerPlateInstanceCount(plateId: string) {
  return Object.values(slicerInstances.value).filter((item) => String(item.plate_id || "") === plateId).length;
}

function selectedSlicerPlateName() {
  const plate = slicerPlates.value.find((item: Record<string, any>) => String(item.id) === selectedSlicerPlateId.value);
  return String(plate?.name || selectedSlicerPlateId.value || "未选择打印盘");
}

function activeSlicerJob() {
  return activeSlicerDraft.value ? slicerJobForDraft(activeSlicerDraft.value) : null;
}

function slicerJobForDraft(draft: SlicerDraft) {
  if (!draft.last_job_id) return null;
  return slicerJobs.value.find((job) => Number(job.id) === Number(draft.last_job_id)) || null;
}

function slicerDraftForJob(job: SlicerJob | null | undefined) {
  if (!job) return null;
  return slicerDrafts.value.find((draft) => Number(draft.id) === Number(job.draft_id)) || null;
}

function slicerJobDraftName(job: SlicerJob | null | undefined) {
  const draft = slicerDraftForJob(job);
  return draft?.name || (job?.draft_id ? `草稿 #${job.draft_id}` : "未知草稿");
}

function slicerJobTime(job: SlicerJob | null | undefined) {
  if (!job) return "-";
  return job.finished_at || job.created_at || "-";
}

function replaceSlicerJob(job: SlicerJob) {
  const index = slicerJobs.value.findIndex((item) => Number(item.id) === Number(job.id));
  if (index >= 0) slicerJobs.value.splice(index, 1, job);
  else slicerJobs.value.unshift(job);
}

function slicerCanDownload(job: SlicerJob | null | undefined) {
  return Boolean(job && job.status === "succeeded" && job.output_path);
}

function slicerCanCancel(job: SlicerJob | null | undefined) {
  return Boolean(job && ["queued", "running"].includes(String(job.status || "")));
}

function slicerCurrentTargetPlate(draft: SlicerDraft) {
  if (activeSlicerDraft.value && Number(activeSlicerDraft.value.id) === Number(draft.id)) {
    return selectedSlicerPlateId.value || "plate_1";
  }
  return "plate_1";
}

function slicerPresetValue(item: SlicerPresetItem | null | undefined) {
  return String(item?.name || item?.path || "").trim();
}

function findSlicerPreset(kind: "machines" | "processes" | "filaments", value: unknown) {
  const wanted = String(value || "").trim();
  if (!wanted) return null;
  return (slicerPresets.value[kind] || []).find((item) => item.name === wanted || item.path === wanted) || null;
}

function slicerPresetAliases(item: SlicerPresetItem | null | undefined) {
  return new Set(
    [item?.name, ...(item?.inherits_chain || [])]
      .map((value) => String(value || "").trim().toLocaleLowerCase())
      .filter(Boolean)
  );
}

function slicerPresetListCompatibility(allowed: string[] | undefined, condition: string | undefined, aliases: Set<string>): SlicerPresetCompatibility {
  if (!aliases.size) return "compatible";
  const normalized = (allowed || []).map((value) => String(value || "").trim().toLocaleLowerCase()).filter(Boolean);
  if (normalized.length) return normalized.some((value) => aliases.has(value)) ? "compatible" : "incompatible";
  return String(condition || "").trim() ? "unknown" : "compatible";
}

function slicerPresetPrinterCompatibility(item: SlicerPresetItem, machine: SlicerPresetItem | null): SlicerPresetCompatibility {
  return slicerPresetListCompatibility(item.compatible_printers, item.compatible_printers_condition, slicerPresetAliases(machine));
}

function slicerFilamentCompatibility(item: SlicerPresetItem, machine: SlicerPresetItem | null, process: SlicerPresetItem | null): SlicerPresetCompatibility {
  const printerState = slicerPresetPrinterCompatibility(item, machine);
  if (printerState === "incompatible") return printerState;
  const processState = slicerPresetListCompatibility(item.compatible_prints, item.compatible_prints_condition, slicerPresetAliases(process));
  if (processState === "incompatible") return processState;
  return printerState === "unknown" || processState === "unknown" ? "unknown" : "compatible";
}

function selectedSlicerMachinePreset() {
  return findSlicerPreset("machines", activeSlicerManifest.value?.presets?.printer);
}

function selectedSlicerProcessPreset() {
  return findSlicerPreset("processes", activeSlicerManifest.value?.presets?.process);
}

function slicerPresetCompatibility(item: SlicerPresetItem): SlicerPresetCompatibility {
  if (item.kind === "process") return slicerPresetPrinterCompatibility(item, selectedSlicerMachinePreset());
  if (item.kind === "filament") return slicerFilamentCompatibility(item, selectedSlicerMachinePreset(), selectedSlicerProcessPreset());
  return "compatible";
}

function slicerPresetOptions(kind: "machines" | "processes" | "filaments") {
  return (slicerPresets.value[kind] || [])
    .filter((item) => item.selectable !== false)
    .filter((item) => kind === "machines" || slicerPresetCompatibility(item) !== "incompatible")
    .slice(0, 2000);
}

function slicerPresetSourceGroup(item: SlicerPresetItem) {
  if (item.preset_group === "user" || item.scope === "user") return "user";
  if (item.preset_group === "bambu") return "bambu";
  if (item.preset_group === "generic") return "generic";
  return /[/\\]system[/\\]BBL[/\\]/i.test(String(item.path || "")) ? "bambu" : "generic";
}

function slicerPresetOptionGroups(kind: "processes" | "filaments") {
  const options = slicerPresetOptions(kind);
  return [
    { key: "user", label: "用户预设" },
    { key: "bambu", label: "Bambu 预设" },
    { key: "generic", label: "通用预设" }
  ].map((group) => ({
    ...group,
    items: options.filter((item) => slicerPresetSourceGroup(item) === group.key)
  })).filter((group) => group.items.length);
}

function slicerPresetLabel(item: SlicerPresetItem) {
  const scope = item.scope === "user" ? "用户" : item.scope === "system" ? "系统" : "";
  const compatibility = slicerPresetCompatibility(item) === "unknown" ? " · 兼容性待确认" : "";
  return `${scope ? `${item.name || item.path || ""} · ${scope}` : String(item.name || item.path || "")}${compatibility}`;
}

function slicerGroupedPresetLabel(item: SlicerPresetItem) {
  const compatibility = slicerPresetCompatibility(item) === "unknown" ? " · 兼容性待确认" : "";
  return `${item.name || item.path || ""}${compatibility}`;
}

function reconcileSlicerPresetSelection() {
  const manifest = activeSlicerManifest.value;
  if (!manifest) return;
  manifest.presets ||= {};
  if (!Array.isArray(manifest.presets.filaments)) manifest.presets.filaments = [];
  const machine = selectedSlicerMachinePreset();
  applySlicerMachineBuildVolume(machine);
  const currentProcessValue = String(manifest.presets.process || "").trim();
  const currentProcess = findSlicerPreset("processes", currentProcessValue);
  const compatibleProcesses = (slicerPresets.value.processes || []).filter((item) => (
    item.selectable !== false && slicerPresetPrinterCompatibility(item, machine) !== "incompatible"
  ));
  if (currentProcess && slicerPresetPrinterCompatibility(currentProcess, machine) === "incompatible") {
    const defaultName = String(machine?.default_print_profile || "").trim();
    const sameLayer = String(currentProcess.layer_height || "").trim();
    const replacement = compatibleProcesses.find((item) => slicerPresetValue(item) === defaultName)
      || compatibleProcesses.find((item) => sameLayer && String(item.layer_height || "").trim() === sameLayer)
      || compatibleProcesses[0];
    manifest.presets.process = slicerPresetValue(replacement);
  } else if (!currentProcessValue && machine) {
    const defaultName = String(machine.default_print_profile || "").trim();
    const replacement = compatibleProcesses.find((item) => slicerPresetValue(item) === defaultName);
    if (replacement) manifest.presets.process = slicerPresetValue(replacement);
  }

  const process = selectedSlicerProcessPreset();
  const currentFilaments = manifest.presets.filaments.map((value: unknown) => String(value || "").trim()).filter(Boolean);
  const retained = currentFilaments.filter((value: string) => {
    const item = findSlicerPreset("filaments", value);
    return !item || slicerFilamentCompatibility(item, machine, process) !== "incompatible";
  });
  if (currentFilaments.length && !retained.length) {
    const replacement = (slicerPresets.value.filaments || []).find((item) => (
      item.selectable !== false && slicerFilamentCompatibility(item, machine, process) !== "incompatible"
    ));
    if (replacement) retained.push(slicerPresetValue(replacement));
  }
  manifest.presets.filaments = retained;
}

function applySlicerMachineBuildVolume(machine: SlicerPresetItem | null) {
  const manifest = activeSlicerManifest.value;
  const source = machine?.build_volume;
  if (!manifest || !source || Number(source.width || 0) <= 0 || Number(source.depth || 0) <= 0) return;
  manifest.build_volume = JSON.parse(JSON.stringify(source));
  if (Array.isArray(manifest.plates)) {
    manifest.plates.forEach((plate: Record<string, any>) => {
      plate.width = Number(source.width);
      plate.depth = Number(source.depth);
    });
  }
}

function onSlicerMachinePresetChange() {
  reconcileSlicerPresetSelection();
}

function onSlicerProcessPresetChange() {
  const process = selectedSlicerProcessPreset();
  if (process?.layer_height && activeSlicerManifest.value?.slice_params) {
    activeSlicerManifest.value.slice_params.layer_height = process.layer_height;
  }
  reconcileSlicerPresetSelection();
}

function validateSlicerDraftBeforeRun(draft: SlicerDraft) {
  if (activeSlicerDraft.value?.id !== draft.id || !activeSlicerManifest.value) return true;
  if (!selectedSlicerPlateId.value) {
    ElMessage.warning("请先选择要导出的打印盘");
    return false;
  }
  if (!currentPlateInstances.value.length) {
    ElMessage.warning("当前打印盘没有模型，请先从待摆区加入模型");
    return false;
  }
  const machine = selectedSlicerMachinePreset();
  const process = selectedSlicerProcessPreset();
  if (process && slicerPresetPrinterCompatibility(process, machine) === "incompatible") {
    ElMessage.warning("当前工艺预设与打印机预设不兼容，请重新选择");
    return false;
  }
  const incompatibleFilament = (activeSlicerManifest.value.presets?.filaments || [])
    .map((value: unknown) => findSlicerPreset("filaments", value))
    .find((item: SlicerPresetItem | null) => item && slicerFilamentCompatibility(item, machine, process) === "incompatible");
  if (incompatibleFilament) {
    ElMessage.warning(`${slicerPresetValue(incompatibleFilament)} 与当前打印机或工艺预设不兼容`);
    return false;
  }
  const layerHeight = String(activeSlicerManifest.value.slice_params?.layer_height || "").trim();
  const layerHeightValue = Number(layerHeight);
  if (!layerHeight || !Number.isFinite(layerHeightValue) || layerHeightValue <= 0 || layerHeightValue > 2) {
    ElMessage.warning("层高需要填写 0 到 2 mm 之间的数字，例如 0.20");
    return false;
  }
  const infill = String(activeSlicerManifest.value.slice_params?.infill_sparse_density || "").trim();
  if (infill) {
    const infillValue = Number(infill.replace(/%$/, ""));
    if (!Number.isFinite(infillValue) || infillValue < 0 || infillValue > 100) {
      ElMessage.warning("填充比例需要填写 0% 到 100%，例如 15%");
      return false;
    }
  }
  for (const item of currentPlateInstances.value) {
    const scale = item.transform?.scale;
    if (Array.isArray(scale) && scale.some((value) => !Number.isFinite(Number(value)) || Number(value) <= 0)) {
      ElMessage.warning(`${slicerInstanceName(item)} 的缩放值必须大于 0`);
      return false;
    }
  }
  if (slicerLayoutValidation.value.state === "pending") {
    ElMessage.warning("模型边界仍在解析，请稍后再开始切片");
    return false;
  }
  // The preview only has axis-aligned bounds. Rotated, concave, or hollow models
  // can have intersecting bounds without their actual meshes overlapping.
  const blockingIssues = slicerLayoutValidation.value.issues.filter((issue) => issue.kind !== "overlap");
  if (blockingIssues.length) {
    ElMessage.warning(blockingIssues[0].message);
    return false;
  }
  return true;
}

function normalizeSlicerManifest(manifest: Record<string, any> | null) {
  if (!manifest) return null;
  manifest.presets ||= {};
  manifest.presets.printer ||= "";
  manifest.presets.process ||= "";
  if (!Array.isArray(manifest.presets.filaments)) manifest.presets.filaments = [];
  manifest.slice_params ||= {};
  manifest.slice_params.layer_height ||= "0.20";
  manifest.slice_params.infill_sparse_density ||= "";
  manifest.slice_params.bed_type ||= "";
  manifest.slice_params.brim_type ||= "auto";
  manifest.slice_params.print_sequence ||= "by_layer";
  manifest.slice_params.support_enable = Boolean(manifest.slice_params.support_enable);
  if (!slicerSupportTypes.includes(manifest.slice_params.support_type)) {
    manifest.slice_params.support_type = "tree(auto)";
  }
  manifest.slice_params.auto_arrange = Boolean(manifest.slice_params.auto_arrange);
  manifest.slice_params.auto_orient = Boolean(manifest.slice_params.auto_orient);
  if (!Array.isArray(manifest.plates)) manifest.plates = [{ id: "plate_1", name: "盘 1", bed_type: "", objects: [] }];
  if (!manifest.instances || typeof manifest.instances !== "object") manifest.instances = {};
  synchronizeSlicerPlateObjects(manifest);
  return manifest;
}

function onSlicerSupportEnableChange(enabled: boolean) {
  const params = activeSlicerManifest.value?.slice_params;
  if (!enabled || !params) return;
  if (!slicerSupportTypes.includes(params.support_type)) params.support_type = "tree(auto)";
}

function slicerSupportTypeIsManual() {
  return String(activeSlicerManifest.value?.slice_params?.support_type || "").endsWith("(manual)");
}

function synchronizeSlicerPlateObjects(manifest: Record<string, any>) {
  const instances = manifest.instances && typeof manifest.instances === "object"
    ? (manifest.instances as Record<string, SlicerInstanceRecord>)
    : {};
  const byPlate = new Map<string, string[]>();
  const staging: string[] = [];
  Object.entries(instances).forEach(([instanceId, instance]) => {
    const plateId = String(instance?.plate_id || "");
    if (!plateId) {
      staging.push(instanceId);
      return;
    }
    const objects = byPlate.get(plateId) || [];
    objects.push(instanceId);
    byPlate.set(plateId, objects);
  });
  for (const plate of Array.isArray(manifest.plates) ? manifest.plates : []) {
    if (!plate || typeof plate !== "object") continue;
    plate.objects = byPlate.get(String(plate.id || "")) || [];
  }
  manifest.staging = staging;
}

function slicerJobTagType(status?: string) {
  if (status === "succeeded") return "success";
  if (status === "failed") return "danger";
  if (status === "running") return "warning";
  if (status === "cancelled") return "info";
  return "info";
}

function slicerJobLabel(status?: string) {
  if (status === "succeeded") return "切片完成";
  if (status === "failed") return "切片失败";
  if (status === "running") return "切片中";
  if (status === "queued") return "排队中";
  if (status === "cancelled") return "已取消";
  return "未切片";
}

function slicerInstanceName(instance: SlicerInstanceRecord) {
  return String(instance.name || instance.object_ref || "未命名模型");
}

function updateSlicerInstanceTransform(payload: {
  instanceId: string;
  transform: { position: number[]; rotation: number[]; scale: number[] };
}) {
  const instance = slicerInstances.value[payload.instanceId];
  if (!instance) return;
  const normalize = (values: number[], fallback: number, minimum?: number) => [0, 1, 2].map((index) => {
    const parsed = Number(values?.[index]);
    const safe = Number.isFinite(parsed) ? parsed : fallback;
    return minimum === undefined ? safe : Math.max(minimum, safe);
  });
  instance.transform = {
    position: normalize(payload.transform.position, 0),
    rotation: normalize(payload.transform.rotation, 0),
    scale: normalize(payload.transform.scale, 1, 0.01)
  };
  selectedSlicerInstanceId.value = payload.instanceId;
}

function updateSlicerInstanceBounds(payload: Record<string, SlicerInstanceBounds>) {
  slicerInstanceBounds.value = payload;
}

function ensureSlicerInstanceTransform(instance: SlicerInstanceRecord) {
  instance.transform ||= {};
  if (!Array.isArray(instance.transform.position)) instance.transform.position = [0, 0, 0];
  if (!Array.isArray(instance.transform.rotation)) instance.transform.rotation = [0, 0, 0];
  if (!Array.isArray(instance.transform.scale)) instance.transform.scale = [1, 1, 1];
  return instance.transform;
}

function setSlicerInstancePlate(instanceId: string, plateId: string) {
  const instance = slicerInstances.value[instanceId];
  if (!instance) return;
  instance.plate_id = plateId;
  if (activeSlicerManifest.value) synchronizeSlicerPlateObjects(activeSlicerManifest.value);
  if (plateId === selectedSlicerPlateId.value) {
    selectedSlicerInstanceId.value = instanceId;
  } else if (selectedSlicerInstanceId.value === instanceId) {
    selectedSlicerInstanceId.value = currentPlateInstances.value[0]?.id || "";
  }
}

function closeSlicerInstanceContextMenu() {
  if (!slicerInstanceContextMenu.value.visible) return;
  slicerInstanceContextMenu.value = { visible: false, x: 0, y: 0, instanceId: "" };
}

function openSlicerInstanceContextMenu(event: MouseEvent, instanceId: string) {
  openSlicerInstanceContextMenuAt(instanceId, event.clientX, event.clientY);
}

function openSlicerInstanceContextMenuAt(instanceId: string, clientX: number, clientY: number) {
  const instance = slicerInstances.value[instanceId];
  if (!instance) return;
  const menuWidth = 236;
  const menuHeight = String(instance.plate_id || "") ? 142 : 76;
  slicerInstanceContextMenu.value = {
    visible: true,
    x: Math.max(10, Math.min(clientX, window.innerWidth - menuWidth - 10)),
    y: Math.max(10, Math.min(clientY, window.innerHeight - menuHeight - 10)),
    instanceId
  };
}

function openSlicerPreviewContextMenu(payload: { instanceId: string; clientX: number; clientY: number }) {
  openSlicerInstanceContextMenuAt(payload.instanceId, payload.clientX, payload.clientY);
}

function moveSlicerContextInstanceToStaging() {
  const instanceId = slicerInstanceContextMenu.value.instanceId;
  const instance = slicerInstances.value[instanceId];
  closeSlicerInstanceContextMenu();
  if (!instance || !String(instance.plate_id || "")) return;
  setSlicerInstancePlate(instanceId, "");
  ElMessage.success("模型对象已移到待摆区");
}

async function deleteSlicerContextInstance() {
  const instanceId = slicerInstanceContextMenu.value.instanceId;
  const instance = slicerInstances.value[instanceId];
  closeSlicerInstanceContextMenu();
  if (!instance || !activeSlicerManifest.value) return;
  try {
    await ElMessageBox.confirm(`确认从草稿中删除“${slicerInstanceName(instance)}”？`, "删除模型对象", {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning"
    });
  } catch {
    return;
  }
  const sourceId = String(instance.source_id || "");
  delete activeSlicerManifest.value.instances[instanceId];
  const sourceStillUsed = Object.values(slicerInstances.value).some((item) => String(item.source_id || "") === sourceId);
  if (sourceId && !sourceStillUsed && Array.isArray(activeSlicerManifest.value.sources)) {
    activeSlicerManifest.value.sources = activeSlicerManifest.value.sources.filter((item: Record<string, any>) => String(item?.id || "") !== sourceId);
  }
  synchronizeSlicerPlateObjects(activeSlicerManifest.value);
  const nextBounds = { ...slicerInstanceBounds.value };
  delete nextBounds[instanceId];
  slicerInstanceBounds.value = nextBounds;
  if (selectedSlicerInstanceId.value === instanceId) selectedSlicerInstanceId.value = currentPlateInstances.value[0]?.id || "";
  ElMessage.success("模型对象已删除");
}

function beginSlicerInstanceDrag(event: DragEvent, instanceId: string) {
  slicerDraggedInstanceId.value = instanceId;
  slicerDropTargetId.value = "";
  if (!event.dataTransfer) return;
  event.dataTransfer.effectAllowed = "move";
  event.dataTransfer.setData("text/plain", instanceId);
}

function markSlicerDropTarget(targetId: string) {
  if (!slicerDraggedInstanceId.value) return;
  slicerDropTargetId.value = targetId;
}

function endSlicerInstanceDrag() {
  slicerDraggedInstanceId.value = "";
  slicerDropTargetId.value = "";
}

function dropSlicerInstance(event: DragEvent, plateId: string) {
  const instanceId = slicerDraggedInstanceId.value || event.dataTransfer?.getData("text/plain") || "";
  const instance = slicerInstances.value[instanceId];
  endSlicerInstanceDrag();
  if (!instance) return;
  const previousPlateId = String(instance.plate_id || "");
  if (previousPlateId === plateId) return;
  setSlicerInstancePlate(instanceId, plateId);
  const target = plateId
    ? slicerPlates.value.find((plate: Record<string, any>) => String(plate.id || "") === plateId)
    : null;
  ElMessage.success(plateId ? `已移动到${String(target?.name || plateId)}` : "已移回待摆区");
}

function autoArrangeCurrentPlate() {
  if (!activeSlicerManifest.value) return;
  const items = currentPlateInstances.value;
  if (!items.length) {
    ElMessage.warning("当前盘没有可摆放的模型");
    return;
  }
  const missing = items.filter((item) => !slicerInstanceBounds.value[item.id]);
  if (missing.length) {
    ElMessage.warning("模型边界仍在解析，暂时无法自动摆盘");
    return;
  }
  const margin = 6;
  const gap = 6;
  const region = slicerPrintableRegion.value;
  const arranged = [...items]
    .map((item) => {
      const bounds = slicerInstanceBounds.value[item.id];
      const transform = ensureSlicerInstanceTransform(slicerInstances.value[item.id]);
      const positionX = Number(transform.position?.[0] || 0);
      const positionY = Number(transform.position?.[1] || 0);
      return {
        item,
        bounds,
        localMinX: bounds.minX - positionX,
        localMinY: bounds.minY - positionY
      };
    })
    .sort((leftItem, rightItem) => rightItem.bounds.depth - leftItem.bounds.depth || rightItem.bounds.width - leftItem.bounds.width);
  const placements = new Map<string, { position: [number, number]; bounds: SlicerBounds2D }>();
  const placedBounds: SlicerBounds2D[] = [];
  const polygonBounds = (polygon: SlicerPoint[]) => ({
    minX: Math.min(...polygon.map((point) => point[0])),
    maxX: Math.max(...polygon.map((point) => point[0])),
    minY: Math.min(...polygon.map((point) => point[1])),
    maxY: Math.max(...polygon.map((point) => point[1]))
  });
  const excludeBounds = region.exclude.length >= 3 ? polygonBounds(region.exclude) : null;
  const overlapsPlaced = (candidate: SlicerBounds2D) => placedBounds.some((placed) => !(
    candidate.minX >= placed.maxX + gap
    || candidate.maxX + gap <= placed.minX
    || candidate.minY >= placed.maxY + gap
    || candidate.maxY + gap <= placed.minY
  ));
  for (const entry of arranged) {
    const width = Math.max(0.1, entry.bounds.width);
    const depth = Math.max(0.1, entry.bounds.depth);
    if (width + margin * 2 > region.maxX - region.minX || depth + margin * 2 > region.maxY - region.minY) {
      ElMessage.warning(`${slicerInstanceName(entry.item)} 尺寸超过当前机型的可打印区域`);
      return;
    }
    const xCandidates = [region.minX + margin, ...region.outer.map((point) => point[0] + margin), ...placedBounds.map((bounds) => bounds.maxX + gap)];
    const yCandidates = [region.minY + margin, ...region.outer.map((point) => point[1] + margin), ...placedBounds.map((bounds) => bounds.maxY + gap)];
    if (excludeBounds) {
      xCandidates.push(excludeBounds.maxX + margin + 0.1);
      yCandidates.push(excludeBounds.maxY + margin + 0.1);
    }
    const candidates = Array.from(new Set(yCandidates.map((value) => Math.round(value * 100) / 100)))
      .flatMap((minY) => Array.from(new Set(xCandidates.map((value) => Math.round(value * 100) / 100))).map((minX) => ({ minX, minY })))
      .sort((left, right) => left.minY - right.minY || left.minX - right.minX);
    const selected = candidates.map(({ minX, minY }) => ({ minX, minY, maxX: minX + width, maxY: minY + depth }))
      .find((candidate) => slicerBoundsWithinPrintableRegion(candidate, margin) && !overlapsPlaced(candidate));
    if (!selected) {
      ElMessage.warning(`当前可打印区域空间不足，无法摆放 ${slicerInstanceName(entry.item)}`);
      return;
    }
    placedBounds.push(selected);
    placements.set(entry.item.id, {
      position: [selected.minX - entry.localMinX, selected.minY - entry.localMinY],
      bounds: selected
    });
  }
  items.forEach((item) => {
    const instance = slicerInstances.value[item.id];
    if (!instance) return;
    const transform = ensureSlicerInstanceTransform(instance);
    const placement = placements.get(item.id);
    if (!placement) return;
    transform.position = [
      Math.round(placement.position[0] * 100) / 100,
      Math.round(placement.position[1] * 100) / 100,
      Number(transform.position?.[2] || 0)
    ];
  });
  activeSlicerManifest.value.slice_params.auto_arrange = false;
  ElMessage.success("已按模型实际尺寸完成当前盘摆放");
}

async function autoOrientCurrentPlate() {
  if (!activeSlicerManifest.value) return;
  const items = currentPlateInstances.value;
  if (!items.length) {
    ElMessage.warning("当前盘没有可调整朝向的模型");
    return;
  }
  const selectedBefore = selectedSlicerInstanceId.value;
  const result = slicerPreviewRef.value?.autoOrientPlate();
  selectedSlicerInstanceId.value = selectedBefore;
  if (!result?.ready) {
    ElMessage.warning("模型仍在加载，暂时无法自动朝向");
    return;
  }
  if (!result.oriented) {
    ElMessage.warning("当前盘模型没有可用的正交朝向");
    return;
  }
  activeSlicerManifest.value.slice_params.auto_orient = false;
  const skipped = result.skipped ? `，${result.skipped} 个模型因尺寸超限已跳过` : "";
  ElMessage.success(`已优化 ${result.oriented} 个模型的朝向${skipped}`);
  await nextTick();
  autoArrangeCurrentPlate();
}

function selectSlicerPlate(plateId: string) {
  selectedSlicerPlateId.value = plateId;
  const first = currentPlateInstances.value[0];
  selectedSlicerInstanceId.value = first?.id || "";
}

async function saveActiveSlicerDraft() {
  if (!activeSlicerDraft.value || !activeSlicerManifest.value) return;
  slicerSaving.value = true;
  try {
    const data = await fetchJson<{ draft?: SlicerDraft; manifest?: Record<string, any> }>(`/api/slicer/drafts/${activeSlicerDraft.value.id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ manifest: activeSlicerManifest.value })
    });
    if (data.draft) activeSlicerDraft.value = data.draft;
    if (data.manifest) activeSlicerManifest.value = data.manifest;
    ElMessage.success("切片草稿已保存");
    await loadSlicerWorkspace();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存切片草稿失败");
  } finally {
    slicerSaving.value = false;
  }
}

function scheduleSlicerAutosave() {
  if (!activeSlicerDraft.value || !activeSlicerManifest.value || slicerEditorLoading.value || slicerAppendingSource.value) return;
  if (slicerAutosaveTimer) window.clearTimeout(slicerAutosaveTimer);
  slicerAutosaveTimer = window.setTimeout(async () => {
    if (!activeSlicerDraft.value || !activeSlicerManifest.value) return;
    try {
      await fetchJson(`/api/slicer/drafts/${activeSlicerDraft.value.id}/autosave`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ manifest: activeSlicerManifest.value })
      });
    } catch (error) {
      console.warn("slicer autosave failed", error);
    }
  }, Math.max(800, Number(slicerAutosaveDelayMs.value || 2000)));
}

async function loadSlicerWorkspace() {
  slicerLoading.value = true;
  try {
    const draftUrl = `/api/slicer/drafts${slicerIncludeDeleted.value ? "?include_deleted=true" : ""}`;
    const [draftData, jobData] = await Promise.all([
      fetchJson<{ drafts?: SlicerDraft[] }>(draftUrl),
      fetchJson<{ jobs?: SlicerJob[] }>("/api/slicer/jobs")
    ]);
    slicerDrafts.value = draftData.drafts || [];
    slicerJobs.value = jobData.jobs || [];
    slicerRecentJobsVisibleCount.value = SLICER_RECENT_JOBS_PAGE_SIZE;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取切片工作台失败");
  } finally {
    slicerLoading.value = false;
  }
}

async function loadSlicerSettings() {
  const data = await fetchJson<{ settings?: Record<string, any> }>("/api/slicer/settings");
  const settings = data.settings || {};
  slicerSettingsForm.value = {
    bambu_studio_bin: String(settings.bambu_studio_bin || ""),
    auto_save_delay_ms: Number(settings.auto_save_delay_ms || 2000),
    slice_timeout_seconds: Number(settings.slice_timeout_seconds || 0)
  };
  slicerAutosaveDelayMs.value = slicerSettingsForm.value.auto_save_delay_ms;
}

async function loadSlicerPresets() {
  slicerPresetLoading.value = true;
  try {
    const data = await fetchJson<{ presets?: { machines?: SlicerPresetItem[]; processes?: SlicerPresetItem[]; filaments?: SlicerPresetItem[]; config_root?: string } }>("/api/slicer/presets");
    slicerPresets.value = {
      machines: data.presets?.machines || [],
      processes: data.presets?.processes || [],
      filaments: data.presets?.filaments || [],
      config_root: data.presets?.config_root || ""
    };
    reconcileSlicerPresetSelection();
  } catch (error) {
    console.warn("load slicer presets failed", error);
  } finally {
    slicerPresetLoading.value = false;
  }
}

async function openSlicerSettings() {
  try {
    await loadSlicerSettings();
    slicerSettingsDialogVisible.value = true;
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取切片设置失败");
  }
}

async function saveSlicerSettings() {
  slicerSettingsSaving.value = true;
  try {
    const data = await fetchJson<{ settings?: Record<string, any> }>("/api/slicer/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(slicerSettingsForm.value)
    });
    if (data.settings) {
      slicerSettingsForm.value = {
        bambu_studio_bin: String(data.settings.bambu_studio_bin || slicerSettingsForm.value.bambu_studio_bin || ""),
        auto_save_delay_ms: Number(data.settings.auto_save_delay_ms || slicerSettingsForm.value.auto_save_delay_ms || 2000),
        slice_timeout_seconds: Number(data.settings.slice_timeout_seconds || slicerSettingsForm.value.slice_timeout_seconds || 0)
      };
      slicerAutosaveDelayMs.value = slicerSettingsForm.value.auto_save_delay_ms;
    }
    slicerSettingsDialogVisible.value = false;
    ElMessage.success("切片设置已保存");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "保存切片设置失败");
  } finally {
    slicerSettingsSaving.value = false;
  }
}

function triggerSlicerUpload() {
  slicerUploadInput.value?.click();
}

function triggerSlicerAppendUpload() {
  if (!activeSlicerDraft.value || slicerAppendingSource.value) return;
  slicerAppendUploadInput.value?.click();
}

async function handleSlicerAppendUpload(event: Event) {
  const input = event.target as HTMLInputElement;
  const files = Array.from(input.files || []);
  input.value = "";
  if (!files.length || !activeSlicerDraft.value) return;
  const draftId = activeSlicerDraft.value.id;
  if (slicerAutosaveTimer) window.clearTimeout(slicerAutosaveTimer);
  slicerAutosaveTimer = null;
  slicerAppendingSource.value = true;
  let addedCount = 0;
  try {
    if (activeSlicerManifest.value) {
      await fetchJson(`/api/slicer/drafts/${draftId}/autosave`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ manifest: activeSlicerManifest.value })
      });
    }
    for (const file of files) {
      const form = new FormData();
      form.append("model_file", file);
      const response: { draft?: SlicerDraft; manifest?: Record<string, any>; added_count?: number } = await fetchJson(
        `/api/slicer/drafts/${draftId}/sources`,
        { method: "POST", body: form }
      );
      if (activeSlicerDraft.value?.id === draftId) {
        if (response.draft) activeSlicerDraft.value = response.draft;
        if (response.manifest) activeSlicerManifest.value = normalizeSlicerManifest(response.manifest);
      }
      addedCount += Number(response.added_count || 0);
    }
    ElMessage.success(`已解析并加入待摆区：${addedCount} 个模型对象`);
    await loadSlicerWorkspace();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "追加模型失败");
  } finally {
    slicerAppendingSource.value = false;
  }
}

async function handleSlicerFileUpload(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  slicerUploading.value = true;
  try {
    const form = new FormData();
    form.append("model_file", file);
    const sourceData = await fetchJson<{ source?: { id?: number } }>("/api/slicer/sources", { method: "POST", body: form });
    const sourceId = Number(sourceData.source?.id || 0);
    if (!sourceId) throw new Error("源文件保存失败");
    const draftName = file.name.replace(/\.(gcode\.)?(3mf|stl|obj)$/i, "");
    await fetchJson("/api/slicer/drafts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: draftName, source_ids: [sourceId] })
    });
    ElMessage.success("切片草稿已创建");
    await loadSlicerWorkspace();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "创建切片草稿失败");
  } finally {
    slicerUploading.value = false;
  }
}

async function detectSlicerBambuStudio() {
  slicerDetecting.value = true;
  try {
    const data = await fetchJson<{ bambu_studio?: { ok?: boolean; path?: string } }>("/api/slicer/bambu-studio/detect", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({})
    });
    if (data.bambu_studio?.ok) {
      slicerSettingsForm.value.bambu_studio_bin = String(data.bambu_studio.path || "");
      await saveSlicerSettings();
      await loadSlicerPresets();
      ElMessage.success(`已检测到 Bambu Studio：${data.bambu_studio.path}`);
    } else {
      ElMessage.warning("没有自动检测到 Bambu Studio，请稍后在设置中手动填写路径");
    }
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "检测 Bambu Studio 失败");
  } finally {
    slicerDetecting.value = false;
  }
}

async function runSlicerDryRun(draft: SlicerDraft) {
  if (!validateSlicerDraftBeforeRun(draft)) return;
  slicerActiveJobId.value = draft.id;
  try {
    if (activeSlicerDraft.value?.id === draft.id) await saveActiveSlicerDraft();
    const data = await fetchJson<{ job?: SlicerJob }>("/api/slicer/jobs", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ draft_id: draft.id, target_plate_id: slicerCurrentTargetPlate(draft), dry_run: true, run_inline: true })
    });
    if (data.job) replaceSlicerJob(data.job);
    ElMessage.success("切片校验已完成，未生成可打印文件");
    await loadSlicerWorkspace();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "切片校验失败");
  } finally {
    slicerActiveJobId.value = null;
  }
}

async function runSlicerSlice(draft: SlicerDraft) {
  if (!validateSlicerDraftBeforeRun(draft)) return;
  slicerActiveJobId.value = draft.id;
  try {
    if (activeSlicerDraft.value?.id === draft.id) await saveActiveSlicerDraft();
    const targetPlateId = slicerCurrentTargetPlate(draft);
    const thumbnailDataUrl = activeSlicerDraft.value?.id === draft.id && selectedSlicerPlateId.value === targetPlateId
      ? slicerPreviewRef.value?.captureThumbnail() || ""
      : "";
    const data = await fetchJson<{ job?: SlicerJob }>("/api/slicer/jobs", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        draft_id: draft.id,
        target_plate_id: targetPlateId,
        dry_run: false,
        auto_start: true,
        thumbnail_data_url: thumbnailDataUrl
      })
    });
    if (data.job) {
      replaceSlicerJob(data.job);
      await pollSlicerJob(data.job.id, draft);
    }
    await loadSlicerWorkspace();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "切片任务启动失败");
  } finally {
    slicerActiveJobId.value = null;
  }
}

async function pollSlicerJob(jobId: number, draft?: SlicerDraft) {
  for (let index = 0; index < 90; index += 1) {
    await new Promise((resolve) => window.setTimeout(resolve, index === 0 ? 800 : 2000));
    const data = await fetchJson<{ job?: SlicerJob; result?: Record<string, any> }>(`/api/slicer/jobs/${jobId}`);
    if (data.job) replaceSlicerJob(data.job);
    const status = data.job?.status || "";
    if (["succeeded", "failed", "cancelled"].includes(status)) {
      if (status === "succeeded") {
        ElMessage.success("切片已完成");
        await openSlicerResult(data.job || { id: jobId }, draft, data.result || {});
      }
      if (status === "failed") ElMessage.error(data.job?.error_message || "切片失败");
      return;
    }
  }
  ElMessage.warning("切片任务仍在后台运行，请稍后刷新查看结果");
}

async function openSlicerResult(job: SlicerJob | null | undefined, draft?: SlicerDraft | null, prefetchedResult?: Record<string, any>) {
  if (!job) return;
  slicerResultDialogVisible.value = true;
  slicerResultLoading.value = true;
  slicerResultJob.value = job;
  slicerResultDraft.value = draft || slicerDraftForJob(job);
  slicerResultData.value = prefetchedResult || {};
  try {
    if (!Object.keys(slicerResultData.value).length) {
      const data = await fetchJson<{ job?: SlicerJob; result?: Record<string, any> }>(`/api/slicer/jobs/${job.id}`);
      if (data.job) {
        slicerResultJob.value = data.job;
        replaceSlicerJob(data.job);
      }
      slicerResultData.value = data.result || {};
    }
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取切片结果失败");
  } finally {
    slicerResultLoading.value = false;
  }
}

function slicerResultOutputPath() {
  return String(slicerResultJob.value?.output_path || slicerResultData.value.output_path || "");
}

function slicerResultFileName() {
  const path = slicerResultOutputPath();
  return path.split(/[\\/]/).pop() || `slicer-job-${slicerResultJob.value?.id || 0}.gcode.3mf`;
}

function slicerResultSize() {
  return fileSizeLabel(Number(slicerResultData.value?.packaged_gcode_3mf?.size || 0));
}

function slicerResultPresetRows() {
  const presets = slicerResultData.value?.presets || {};
  const filaments = Array.isArray(presets.filaments) ? presets.filaments.join("、") : String(presets.filaments || "");
  return [
    { label: "打印机", value: String(presets.printer || "未记录") },
    { label: "工艺", value: String(presets.process || "未记录") },
    { label: "耗材", value: filaments || "未记录" }
  ];
}

function slicerResultParameterRows() {
  const options = slicerResultData.value?.slice_options || {};
  const labels: Record<string, string> = {
    layer_height: "层高",
    bed_type: "打印板",
    infill_sparse_density: "填充密度",
    brim_type: "裙边",
    print_sequence: "打印顺序",
    support_enable: "支撑",
    support_type: "支撑类型",
    auto_arrange: "自动摆盘",
    auto_orient: "自动朝向"
  };
  const values: Record<string, Record<string, string>> = {
    bed_type: {
      textured_plate: "纹理 PEI 板",
      smooth_plate: "光面 PEI 板",
      cool_plate: "低温板",
      engineering_plate: "工程板",
      supertack_plate: "Supertack 板"
    },
    brim_type: { auto: "自动", auto_brim: "自动", no_brim: "关闭", outer_only: "仅外侧" },
    print_sequence: { by_layer: "逐层打印", "by layer": "逐层打印", by_object: "逐个对象", "by object": "逐个对象" },
    support_type: {
      "normal(auto)": "普通（自动）",
      "tree(auto)": "树状（自动）",
      "normal(manual)": "普通（手动）",
      "tree(manual)": "树状（手动）"
    }
  };
  return Object.entries(options).map(([key, value]) => ({
    label: labels[key] || key,
    value: typeof value === "boolean"
      ? (value ? "开启" : "关闭")
      : key === "layer_height" && value
        ? `${value} mm`
        : values[key]?.[String(value)] || String(value || "默认")
  }));
}

async function moveResultDraftToRecycle() {
  const draft = slicerResultDraft.value;
  if (!draft) return;
  try {
    await fetchJson(`/api/slicer/drafts/${draft.id}`, { method: "DELETE" });
    if (activeSlicerDraft.value?.id === draft.id) closeSlicerEditor();
    slicerResultDialogVisible.value = false;
    await loadSlicerWorkspace();
    ElMessage.success("切片草稿已移入回收站，结果文件仍保留在任务历史中");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "移动草稿失败");
  }
}

async function openSlicerHistory(draft: SlicerDraft) {
  slicerHistoryDraft.value = draft;
  slicerHistoryDialogVisible.value = true;
  await refreshSlicerHistory();
}

async function refreshSlicerHistory() {
  const draft = slicerHistoryDraft.value;
  if (!draft) return;
  slicerHistoryLoading.value = true;
  try {
    const data = await fetchJson<{ jobs?: SlicerJob[] }>(`/api/slicer/jobs?draft_id=${draft.id}`);
    slicerHistoryJobs.value = (data.jobs || []).slice(0, 3);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "读取草稿切片历史失败");
  } finally {
    slicerHistoryLoading.value = false;
  }
}

async function downloadSlicerJob(job: SlicerJob | null | undefined) {
  if (!job) return;
  try {
    const response = await fetch(`/api/slicer/jobs/${job.id}/download`);
    if (!response.ok) throw new Error(await response.text());
    const filename = await downloadResponse(response, `slicer-job-${job.id}.gcode.3mf`);
    ElMessage.success(`已下载 ${filename}`);
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "下载切片文件失败");
  }
}

async function importSlicerJob(job: SlicerJob | null | undefined, draft?: SlicerDraft | null) {
  if (!job) return;
  try {
    const { value } = await ElMessageBox.prompt("导入后会在模型库中新建模型，并把切片结果作为一个版本保存。", "导入模型库", {
      confirmButtonText: "导入",
      cancelButtonText: "取消",
      inputValue: draft?.name || `切片任务 ${job.id}`,
      inputPlaceholder: "模型名称"
    });
    const data = await fetchJson<{ model?: { id?: number } }>(`/api/slicer/jobs/${job.id}/import-model-library`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ model_name: value || draft?.name || "" })
    });
    ElMessage.success(`已导入模型库${data.model?.id ? ` #${data.model.id}` : ""}`);
    await loadModels();
  } catch (error) {
    if (String(error).includes("cancel")) return;
    ElMessage.error(error instanceof Error ? error.message : "导入模型库失败");
  }
}

async function deleteSlicerDraft(draft: SlicerDraft) {
  try {
    await ElMessageBox.confirm(`确认把「${draft.name || "未命名草稿"}」移入回收站？`, "删除切片草稿", {
      confirmButtonText: "移入回收站",
      cancelButtonText: "取消",
      type: "warning"
    });
    await fetchJson(`/api/slicer/drafts/${draft.id}`, { method: "DELETE" });
    if (activeSlicerDraft.value?.id === draft.id) closeSlicerEditor();
    await loadSlicerWorkspace();
    ElMessage.success("切片草稿已移入回收站");
  } catch (error) {
    if (String(error).includes("cancel")) return;
    ElMessage.error(error instanceof Error ? error.message : "删除切片草稿失败");
  }
}

async function restoreSlicerDraft(draft: SlicerDraft) {
  try {
    await fetchJson(`/api/slicer/drafts/${draft.id}/restore`, { method: "POST" });
    await loadSlicerWorkspace();
    ElMessage.success("切片草稿已恢复");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "恢复切片草稿失败");
  }
}

async function duplicateSlicerDraft(draft: SlicerDraft) {
  try {
    const { value } = await ElMessageBox.prompt("复制后会创建一个新的独立草稿，源文件继续复用。", "复制切片草稿", {
      confirmButtonText: "复制",
      cancelButtonText: "取消",
      inputValue: `${draft.name || "未命名草稿"} 副本`,
      inputPlaceholder: "新草稿名称"
    });
    const data = await fetchJson<{ draft?: SlicerDraft }>(`/api/slicer/drafts/${draft.id}/duplicate`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: value || "" })
    });
    await loadSlicerWorkspace();
    ElMessage.success(`已复制为「${data.draft?.name || value || "新草稿"}」`);
  } catch (error) {
    if (String(error).includes("cancel")) return;
    ElMessage.error(error instanceof Error ? error.message : "复制切片草稿失败");
  }
}

async function cancelSlicerJob(job: SlicerJob | null | undefined) {
  if (!job) return;
  try {
    await ElMessageBox.confirm("确认取消这个切片任务？运行中的任务会标记为取消，已启动的底层进程可能需要等待退出。", "取消切片任务", {
      confirmButtonText: "取消任务",
      cancelButtonText: "返回",
      type: "warning"
    });
    const data = await fetchJson<{ job?: SlicerJob }>(`/api/slicer/jobs/${job.id}/cancel`, { method: "POST" });
    if (data.job) replaceSlicerJob(data.job);
    ElMessage.success("切片任务已取消");
  } catch (error) {
    if (String(error).includes("cancel")) return;
    ElMessage.error(error instanceof Error ? error.message : "取消切片任务失败");
  }
}

async function viewSlicerJobLog(job: SlicerJob | null | undefined) {
  if (!job) return;
  slicerLogDialogVisible.value = true;
  slicerLogLoading.value = true;
  slicerLogTitle.value = `切片任务 #${job.id}`;
  slicerLogText.value = "";
  try {
    const response = await fetch(`/api/slicer/jobs/${job.id}/log`);
    if (!response.ok) throw new Error(await response.text());
    slicerLogText.value = (await response.text()).trim() || "暂无日志内容";
  } catch (error) {
    slicerLogText.value = error instanceof Error ? error.message : "读取切片日志失败";
  } finally {
    slicerLogLoading.value = false;
  }
}

async function openSlicerDraft(draft: SlicerDraft) {
  slicerEditorLoading.value = true;
  try {
    const data = await fetchJson<{ draft?: SlicerDraft; manifest?: Record<string, any> }>(`/api/slicer/drafts/${draft.id}`);
    activeSlicerDraft.value = data.draft || draft;
    activeSlicerManifest.value = normalizeSlicerManifest(data.manifest || null);
    slicerInstanceBounds.value = {};
    const plates = Array.isArray(activeSlicerManifest.value?.plates) ? activeSlicerManifest.value.plates : [];
    const instances = activeSlicerManifest.value?.instances && typeof activeSlicerManifest.value.instances === "object"
      ? Object.values(activeSlicerManifest.value.instances) as Array<Record<string, any>>
      : [];
    const firstPlate = plates.find((plate: Record<string, any>) => (
      instances.some((instance) => String(instance.plate_id || "") === String(plate.id || ""))
    )) || plates[0] || null;
    selectedSlicerPlateId.value = String(firstPlate?.id || "plate_1");
    const firstInstance = Object.entries(activeSlicerManifest.value?.instances || {}).find(([, value]) => String((value as Record<string, any>).plate_id || "") === selectedSlicerPlateId.value);
    selectedSlicerInstanceId.value = firstInstance?.[0] || "";
    reconcileSlicerPresetSelection();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "打开切片草稿失败");
  } finally {
    slicerEditorLoading.value = false;
  }
}

function closeSlicerEditor() {
  if (slicerAutosaveTimer) window.clearTimeout(slicerAutosaveTimer);
  slicerAutosaveTimer = null;
  closeSlicerInstanceContextMenu();
  activeSlicerDraft.value = null;
  activeSlicerManifest.value = null;
  selectedSlicerInstanceId.value = "";
  slicerInstanceBounds.value = {};
}

onMounted(() => {
  pageWidth.value = readPageWidth();
  pageOverviewColumns.value = readPageCardColumns(PAGE_OVERVIEW_COLUMNS_KEY, 4);
  pageDashboardColumns.value = readPageCardColumns(PAGE_DASHBOARD_COLUMNS_KEY, 4);
  dashboardRefreshSeconds.value = readRefreshSeconds(REFRESH_SECONDS_KEY, 5);
  snapshotRefreshSeconds.value = readRefreshSeconds(SNAPSHOT_SECONDS_KEY, 5);
  selectedDashboardGroup.value = readDashboardGroupFilter();
  frameInterpolationEnabled.value = window.localStorage.getItem(CAMERA_INTERPOLATION_KEY) === "1";
  cloudCameraAutoRefreshEnabled.value = window.localStorage.getItem(CLOUD_CAMERA_AUTO_REFRESH_KEY) === "1";
  storageCollapsed.value = readStorageCollapsed();
  slicerRecentJobsCollapsed.value = readSlicerRecentJobsCollapsed();
  harvestAcknowledged.value = readHarvestAcknowledged();
  void loadAiDetectionSettings();
  void loadAIDetectionStatus();
  setViewHash(activeView.value, true);
  window.addEventListener("hashchange", syncViewFromHash);
  window.addEventListener("popstate", syncViewFromHash);
  window.addEventListener("click", closeModelContextMenu);
  window.addEventListener("click", closeSlicerInstanceContextMenu);
  window.addEventListener("resize", closeModelContextMenu);
  window.addEventListener("resize", closeSlicerInstanceContextMenu);
  window.addEventListener("resize", updateShellNavScroll);
  window.addEventListener("scroll", closeModelContextMenu, true);
  window.addEventListener("scroll", closeSlicerInstanceContextMenu, true);
  window.addEventListener("keydown", handleModelContextMenuKeydown);
  loadPrinters();
  loadModels();
  if (activeView.value === "slicer") {
    loadSlicerSettings();
    loadSlicerPresets();
    loadSlicerWorkspace();
  }
  loadCameraStatus();
  if (initialHasSession) {
    loadCloudAccounts();
    loadCloudPrinters();
  }
  scheduleDashboardRefresh();
  scheduleSnapshotRefresh();
  scheduleDashboardEnterRefresh();
  setupCloudCameraObserver();
  updateShellNavScroll();
  if (typeof ResizeObserver !== "undefined" && shellNav.value) {
    shellNavResizeObserver = new ResizeObserver(() => updateShellNavScroll());
    shellNavResizeObserver.observe(shellNav.value);
  }
  void nextTick(async () => {
    await syncShellNavPosition(true);
  });
});

onBeforeUnmount(() => {
  if (dashboardRefreshTimer) window.clearInterval(dashboardRefreshTimer);
  if (snapshotRefreshTimer) window.clearInterval(snapshotRefreshTimer);
  if (slicerAutosaveTimer) window.clearTimeout(slicerAutosaveTimer);
  cloudCameraObserver?.disconnect();
  if (modelFilterTimer) window.clearTimeout(modelFilterTimer);
  if (dashboardEnterRefreshTimer) window.clearTimeout(dashboardEnterRefreshTimer);
  cancelBatchPostPrintRefresh();
  clearDashboardFollowupReloads();
  window.removeEventListener("hashchange", syncViewFromHash);
  window.removeEventListener("popstate", syncViewFromHash);
  window.removeEventListener("click", closeModelContextMenu);
  window.removeEventListener("click", closeSlicerInstanceContextMenu);
  window.removeEventListener("resize", closeModelContextMenu);
  window.removeEventListener("resize", closeSlicerInstanceContextMenu);
  window.removeEventListener("resize", updateShellNavScroll);
  shellNavResizeObserver?.disconnect();
  shellNavResizeObserver = null;
  window.removeEventListener("scroll", closeModelContextMenu, true);
  window.removeEventListener("scroll", closeSlicerInstanceContextMenu, true);
  window.removeEventListener("keydown", handleModelContextMenuKeydown);
});

watch(
  () => filteredDashboardPrinters.value.map((printer) => printer.serial).join(","),
  () => setupCloudCameraObserver(),
  { flush: "post" }
);

watch(
  [modelQuery, selectedGroups, selectedTags],
  () => {
    modelPage.value = 1;
    scheduleModelFilter();
  },
  { deep: true }
);

watch(modelSort, () => {
  modelPage.value = 1;
});

watch([modelPageSize, sortedModels], () => {
  const maxPage = Math.max(1, Math.ceil(sortedModels.value.length / modelPageSize.value));
  if (modelPage.value > maxPage) {
    modelPage.value = maxPage;
  }
});

watch(batchPrintOptions, saveBatchPrintOptions, { deep: true });
watch(pageWidth, savePageWidth);
watch(pageOverviewColumns, (value) => savePageCardColumns(PAGE_OVERVIEW_COLUMNS_KEY, value));
watch(pageDashboardColumns, (value) => savePageCardColumns(PAGE_DASHBOARD_COLUMNS_KEY, value));

watch(activeSlicerManifest, scheduleSlicerAutosave, { deep: true });

watch(slicerIncludeDeleted, () => loadSlicerWorkspace());

watch(activeView, () => {
  void nextTick(async () => {
    await syncShellNavPosition(true);
  });
});
</script>

<template>
  <el-container class="app-shell">
    <el-header class="shell-header">
      <a
        class="brand-block"
        href="#dashboard"
        title="返回打印机群控首页"
        aria-label="返回打印机群控首页"
        @click.prevent="selectView('dashboard')"
      >
        <img class="brand-logo" :src="brandLogo" alt="Bambu Deck图标">
        <div class="brand-copy">
          <strong>Bambu Deck</strong>
          <span>Bambu Deck</span>
        </div>
      </a>
      <div class="shell-nav-shell">
        <button v-show="shellNavOverflow && shellNavCanLeft" class="shell-nav-arrow" type="button" aria-label="向左滚动主导航" @click="scrollShellNav(-1)">
          <el-icon><ArrowLeft /></el-icon>
        </button>
        <nav ref="shellNav" class="shell-nav" aria-label="主导航" @scroll.passive="updateShellNavScroll" @wheel="handleShellNavWheel">
        <button
          class="shell-nav-item"
          :class="{ active: activeView === 'overview' }"
          type="button"
          :aria-current="activeView === 'overview' ? 'page' : undefined"
          @click="selectView('overview')"
        >
          <span class="shell-nav-icon"><el-icon><Monitor /></el-icon></span>
          <span>群控预览</span>
        </button>
        <button
          class="shell-nav-item"
          :class="{ active: activeView === 'dashboard' }"
          type="button"
          :aria-current="activeView === 'dashboard' ? 'page' : undefined"
          @click="selectView('dashboard')"
        >
          <span class="shell-nav-icon"><el-icon><Operation /></el-icon></span>
          <span>打印机群控</span>
        </button>
        <button
          class="shell-nav-item"
          :class="{ active: activeView === 'models' }"
          type="button"
          :aria-current="activeView === 'models' ? 'page' : undefined"
          @click="selectView('models')"
        >
          <span class="shell-nav-icon"><el-icon><Collection /></el-icon></span>
          <span>模型库</span>
        </button>
        <button
          class="shell-nav-item"
          :class="{ active: activeView === 'slicer' }"
          type="button"
          :aria-current="activeView === 'slicer' ? 'page' : undefined"
          @click="selectView('slicer')"
        >
          <span class="shell-nav-icon"><el-icon><MagicStick /></el-icon></span>
          <span>切片工作台</span>
        </button>
        <button
          class="shell-nav-item"
          :class="{ active: activeView === 'account' }"
          type="button"
          :aria-current="activeView === 'account' ? 'page' : undefined"
          @click="selectView('account')"
        >
          <span class="shell-nav-icon"><el-icon><Key /></el-icon></span>
          <span>账号与导入</span>
        </button>
        </nav>
        <button v-show="shellNavOverflow && shellNavCanRight" class="shell-nav-arrow" type="button" aria-label="向右滚动主导航" @click="scrollShellNav(1)">
          <el-icon><ArrowRight /></el-icon>
        </button>
      </div>
      <div class="header-actions">
        <el-tag effect="dark" round>{{ headerSessionLabel }}</el-tag>
        <el-button plain :disabled="!lastResult" @click="resultDrawerVisible = true">最近操作</el-button>
        <el-dropdown trigger="click" @command="setPageWidth">
          <el-button plain>页宽：{{ pageWidthLabel() }}</el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item v-for="option in pageWidthOptions" :key="option.value" :command="option.value">
                {{ option.label }}
              </el-dropdown-item>
              <div v-if="pageWidth === 'full'" class="page-width-dropdown-settings" @click.stop>
                <div class="page-width-dropdown-title">满铺卡片列数</div>
                <label class="page-width-setting-row">
                  <span>群控预览</span>
                  <el-select v-model="pageOverviewColumns" size="small">
                    <el-option v-for="option in pageCardColumnOptions" :key="`overview-columns-${option.value}`" :label="option.label" :value="option.value" />
                  </el-select>
                </label>
                <label class="page-width-setting-row">
                  <span>打印机群控</span>
                  <el-select v-model="pageDashboardColumns" size="small">
                    <el-option v-for="option in pageCardColumnOptions" :key="`dashboard-columns-${option.value}`" :label="option.label" :value="option.value" />
                  </el-select>
                </label>
              </div>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button plain @click="logoutSystem">退出系统</el-button>
      </div>
    </el-header>

    <el-main
      :class="[
        'shell-main',
        `page-width-${pageWidth}`,
        `overview-columns-${pageOverviewColumns}`,
        `dashboard-columns-${pageDashboardColumns}`
      ]"
    >
      <section v-show="activeView === 'overview'" class="workbench overview-workbench">
        <div class="overview-hero">
          <div>
            <span class="overview-kicker">Fleet Overview</span>
            <h1>群控预览</h1>
            <p>以更低信息密度俯视所有打印机，优先发现打印中、待收菜、离线与异常状态。</p>
            <small class="refresh-note">
              最后刷新 {{ dashboardLoadedAt || '等待同步' }}
              <span>{{ dashboardSyncStatus }}</span>
            </small>
          </div>
          <div class="overview-hero-actions">
            <el-radio-group
              :model-value="overviewCardView"
              size="small"
              class="overview-view-switch"
              @change="(value: string | number | boolean) => setOverviewCardView(value === 'camera' ? 'camera' : 'info')"
            >
              <el-radio-button label="info">模型信息</el-radio-button>
              <el-radio-button label="camera">实时画面</el-radio-button>
            </el-radio-group>
            <el-switch
              :model-value="overviewAiVisionEnabled"
              :loading="aiDetectionLoading || aiDetectionSaving"
              active-text="AI 炒面检测"
              inactive-text="AI 检测关闭"
              @change="(value: string | number | boolean) => setOverviewAiVisionEnabled(Boolean(value))"
            />
            <el-button circle plain :icon="Setting" title="配置 AI 检测与飞书告警" @click="openAiDetectionSettings()" />
            <McpAccess v-if="activeView === 'overview'" />
            <WebhookSettings />
            <el-button round :icon="Refresh" :loading="loadingPrinters" @click="loadPrinters">刷新显示</el-button>
            <el-button round type="primary" plain :icon="RefreshRight" @click="refreshAllPrinters">后台同步</el-button>
          </div>
        </div>

        <div class="overview-stats">
          <button
            v-for="stat in overviewStatusStats"
            :key="stat.key"
            class="overview-stat-pill"
            :class="[stat.className, { active: dashboardStatus === (stat.key === 'total' ? 'all' : stat.key) }]"
            type="button"
            @click="dashboardStatus = stat.key === 'total' ? 'all' : stat.key"
          >
            <span>{{ stat.label }}</span>
            <strong>{{ stat.value }}</strong>
          </button>
        </div>

        <el-card class="overview-filter-card" shadow="never">
          <el-select v-model="selectedDashboardGroup" class="overview-filter-select" @change="changeDashboardGroup">
            <el-option label="全部分组" value="__all__" />
            <el-option v-for="group in dashboardGroups" :key="`overview-${group.name}`" :label="`${group.name} (${group.count})`" :value="group.name" />
          </el-select>
          <el-select v-model="dashboardStatus" class="overview-filter-select" placeholder="状态">
            <el-option label="全部状态" value="all" />
            <el-option label="在线" value="online" />
            <el-option label="打印中" value="printing" />
            <el-option label="待收菜" value="harvest" />
            <el-option label="暂停" value="paused" />
            <el-option label="空闲" value="idle" />
            <el-option label="未知/离线" value="offline" />
          </el-select>
          <el-input
            v-model="dashboardQuery"
            clearable
            class="overview-query"
            :prefix-icon="Search"
            placeholder="搜索打印机名称 / Serial / 分组 / 任务"
          />
          <el-button round @click="clearDashboardFilters">清空</el-button>
          <span class="filter-summary">{{ dashboardFilterSummary }}</span>
        </el-card>

        <div class="overview-layout" v-loading="loadingPrinters">
          <div class="overview-printer-grid">
            <article
              v-for="printer in filteredDashboardPrinters"
              :key="`overview-${printer.serial}`"
              class="overview-printer-card"
              :data-printer-serial="printer.serial"
              :class="`state-${printerOverviewState(printer)}`"
              role="button"
              tabindex="0"
              :title="`打开 ${printer.name || displaySerial(printer.serial)} 的群控卡片`"
              @click="openDashboardFromOverview(printer)"
              @keydown.enter.prevent="openDashboardFromOverview(printer)"
              @keydown.space.prevent="openDashboardFromOverview(printer)"
            >
              <div class="overview-card-head">
                <div>
                  <strong>{{ printer.name || displaySerial(printer.serial) }}</strong>
                  <small
                    class="masked-serial clickable"
                    :title="serialToggleTitle(printer.serial)"
                    @click.stop="toggleSerialReveal(printer.serial)"
                  >{{ displaySerial(printer.serial) }}</small>
                </div>
                <div class="overview-card-head-actions">
                  <el-tag
                    v-if="aiDetectionStateFor(printer) || overviewAiVisionEnabled"
                    size="small"
                    effect="light"
                    :type="aiDetectionStatusType(aiDetectionStateFor(printer)?.last_status)"
                    class="overview-ai-pill"
                    @click.stop="openAIDetectionLogs(printer)"
                  >{{ aiDetectionStatusLabel(aiDetectionStateFor(printer)?.last_status) }}</el-tag>
                  <el-button
                    text
                    size="small"
                    class="overview-camera-toggle"
                    :title="overviewCardCameraEnabled(printer) ? '切换到模型信息' : '切换到实时画面'"
                    @click.stop="toggleOverviewCardCamera(printer)"
                  >
                    <el-icon><Monitor v-if="overviewCardCameraEnabled(printer)" /><VideoCamera v-else /></el-icon>
                    <span>视频</span>
                  </el-button>
                  <span class="overview-state-pill" :class="`state-${printerOverviewState(printer)}`">
                    <i aria-hidden="true"></i>{{ overviewStateLabel(printer) }}
                  </span>
                </div>
              </div>

              <div v-if="overviewCardCameraEnabled(printer)" class="overview-camera-body">
                <InterpolatedMjpeg
                  v-if="printerLiveVideoAvailable(printer) && overviewCameraIsActive(printer)"
                  class="overview-camera-stream"
                  :compact="true"
                  :src="printerLiveStreamUrl(printer)"
                  :enabled="true"
                  :active="true"
                />
                <div v-else class="overview-camera-empty">
                  <el-icon><VideoCamera /></el-icon>
                  <strong>{{ !printerLiveVideoAvailable(printer) ? '摄像头暂不可用' : overviewCameraWaiting(printer) ? '摄像头资源排队中' : '进入可视区域后连接' }}</strong>
                  <span>{{ !printerLiveVideoAvailable(printer) ? (printer.online ? '等待摄像头通道连接' : '打印机当前离线') : overviewCameraWaiting(printer) ? `当前最多同时显示 ${OVERVIEW_CAMERA_MAX_ACTIVE} 台` : '滚动到卡片后自动开始取流' }}</span>
                </div>
                <div class="overview-camera-overlay">
                  <span>{{ printer.job?.name || '未打印' }}</span>
                  <strong>{{ Number(printer.job?.progress || 0) }}%</strong>
                  <el-button size="small" plain @click.stop="openAIDetectionLogs(printer)">AI 日志</el-button>
                </div>
              </div>
              <div v-else class="overview-card-body">
                <button
                  v-if="printer.online && (printer.job?.active || printerHarvestPending(printer))"
                  class="overview-thumb"
                  type="button"
                  @click.stop="openPreview(printer.job?.name || '当前模型', printerJobThumbnail(printer), `${printer.name || displaySerial(printer.serial)} · ${printer.job?.progress || 0}%`)"
                >
                  <el-image :src="printerJobThumbnail(printer)" fit="contain" lazy />
                </button>
                <div v-else class="overview-thumb overview-thumb-empty">
                  <el-icon><Collection /></el-icon>
                </div>

                <div class="overview-progress-zone">
                  <div class="overview-job-line">
                    <strong :title="printer.job?.raw_name || printer.job?.file || printer.job?.name || '未打印'">{{ printer.job?.name || (printer.online ? '未打印' : '离线') }}</strong>
                    <span>{{ Number(printer.job?.progress || 0) }}%</span>
                  </div>
                  <el-progress
                    :percentage="Number(printer.job?.progress || 0)"
                    :stroke-width="9"
                    :show-text="false"
                    :status="printerOverviewState(printer) === 'error' ? 'exception' : printerOverviewState(printer) === 'harvest' ? 'warning' : printerOverviewState(printer) === 'printing' ? 'success' : undefined"
                  />
                  <div class="overview-mini-pills">
                    <span>{{ printer.machine_group || '未分组' }}</span>
                    <span v-if="printer.job?.remaining_minutes">剩余 {{ printer.job?.remaining_minutes }} 分钟</span>
                    <span v-if="printer.job?.current_layer || printer.job?.total_layers">层 {{ printer.job?.current_layer || 0 }}/{{ printer.job?.total_layers || 0 }}</span>
                    <span v-if="printer.bed_type">{{ bedTypeLabel(printer.bed_type) }}</span>
                  </div>
                  <div v-if="aiDetectionStateFor(printer)?.last_description" class="overview-ai-description" :title="aiDetectionStateFor(printer)?.last_description">
                    {{ aiDetectionStateFor(printer)?.last_description }}
                  </div>
                </div>
              </div>

              <div v-if="printerOverviewState(printer) === 'harvest'" class="overview-harvest-actions">
                <span>打印完成，等待取件确认</span>
                <div>
                  <el-button round size="small" type="warning" @click.stop="resetPrinterHarvest(printer)">收菜完成</el-button>
                  <el-button round size="small" plain @click.stop="openCloudTaskHistory(printer)">{{ printer.print_block_reason ? '云历史' : '重新打印' }}</el-button>
                </div>
              </div>
              <div v-else-if="printerOverviewState(printer) === 'error'" class="overview-alert-line">
                <el-icon><WarnTriangleFilled /></el-icon>
                <span :title="overviewHmsText(printer)">{{ overviewHmsText(printer) }}</span>
              </div>
              <div v-else class="overview-card-foot">
                <span>{{ printer.connection?.label || '待同步' }}</span>
                <span>{{ printer.host || (printer.online ? 'IP 待同步' : offlineReason(printer) || '离线') }}</span>
              </div>
            </article>

            <el-empty v-if="!filteredDashboardPrinters.length && !loadingPrinters" description="没有匹配的打印机" />
          </div>

          <aside class="overview-harvest-panel">
            <div class="overview-panel-head">
              <div>
                <strong>收菜队列</strong>
                <small>{{ overviewHarvestPrinters.length }} 台等待确认</small>
              </div>
              <el-tag round :type="overviewAiVisionEnabled ? 'success' : 'info'">{{ overviewAiVisionEnabled ? 'AI 巡检运行中' : '手动模式' }}</el-tag>
            </div>
            <div v-if="overviewHarvestPrinters.length" class="overview-harvest-list">
              <button v-for="printer in overviewHarvestPrinters" :key="`harvest-${printer.serial}`" type="button" @click="resetPrinterHarvest(printer)">
                <span><strong>{{ printer.name || displaySerial(printer.serial) }}</strong><small>{{ printer.job?.name || '打印完成' }}</small></span>
                <em>收菜完成</em>
              </button>
            </div>
            <div v-else class="overview-harvest-empty">
              <el-icon><CircleCheckFilled /></el-icon>
              <span>暂无待收菜打印机</span>
            </div>
          </aside>
        </div>
      </section>

      <section
        v-show="activeView === 'dashboard'"
        class="workbench dashboard-workbench"
      >
        <div class="page-head">
          <div>
            <h1>打印机群控</h1>
            <p>中国区拓竹设备状态与操作台</p>
            <small class="refresh-note">
              最后刷新 {{ dashboardLoadedAt || '等待同步' }}
              <span>{{ dashboardSyncStatus }}</span>
            </small>
          </div>
          <div class="page-actions">
            <el-select v-model="selectedDashboardGroup" class="group-select" @change="changeDashboardGroup">
              <el-option label="全部分组" value="__all__" />
              <el-option v-for="group in dashboardGroups" :key="group.name" :label="`${group.name} (${group.count})`" :value="group.name" />
            </el-select>
            <el-select :model-value="dashboardRefreshSeconds" class="refresh-select" @change="(value: number) => setDashboardRefreshSeconds(Number(value))">
              <el-option label="状态刷新 关闭" :value="0" />
              <el-option label="状态刷新 5 秒" :value="5" />
              <el-option label="状态刷新 10 秒" :value="10" />
              <el-option label="状态刷新 30 秒" :value="30" />
            </el-select>
            <el-select :model-value="snapshotRefreshSeconds" class="refresh-select" @change="(value: number) => setSnapshotRefreshSeconds(Number(value))">
              <el-option label="摄像头刷新 关闭" :value="0" />
              <el-option label="摄像头刷新 2 秒" :value="2" />
              <el-option label="摄像头刷新 5 秒" :value="5" />
              <el-option label="摄像头刷新 10 秒" :value="10" />
              <el-option label="摄像头刷新 30 秒" :value="30" />
            </el-select>
            <label class="cloud-camera-global-toggle" title="仅控制群控卡片中的云摄像头静态画面，手动实时查看不受影响">
              <el-icon><VideoCamera /></el-icon>
              <span>云摄像头自动刷新</span>
              <el-switch
                :model-value="cloudCameraAutoRefreshEnabled"
                inline-prompt
                active-text="开"
                inactive-text="关"
                @change="(value: string | number | boolean) => setCloudCameraAutoRefreshEnabled(Boolean(value))"
              />
            </label>
            <el-button :icon="Refresh" :loading="loadingPrinters" @click="loadPrinters">刷新显示</el-button>
            <el-button type="primary" plain :icon="RefreshRight" @click="refreshAllPrinters">后台同步</el-button>
            <el-button plain :icon="Operation" @click="openOrderDialog">编辑排序</el-button>
            <el-button @click="labelsVisible = true">设备标签 · NFC</el-button>
          </div>
        </div>

        <div class="dashboard-group-strip">
          <el-segmented
            v-model="selectedDashboardGroup"
            :options="dashboardGroupOptions"
            @change="changeDashboardGroup"
          />
        </div>

        <el-card class="dashboard-filter-card" shadow="never">
          <el-input
            v-model="dashboardQuery"
            clearable
            class="query-input"
            :prefix-icon="Search"
            placeholder="搜索打印机名称 / Serial / 分组 / IP / 状态"
          />
          <el-select v-model="dashboardStatus" placeholder="状态">
            <el-option label="全部状态" value="all" />
            <el-option label="在线" value="online" />
            <el-option label="本地 MQTT" value="local" />
            <el-option label="打印中" value="printing" />
            <el-option label="暂停" value="paused" />
            <el-option label="待收菜" value="harvest" />
            <el-option label="空闲" value="idle" />
            <el-option label="未知/离线" value="offline" />
          </el-select>
          <el-button @click="clearDashboardFilters">清空</el-button>
          <span class="filter-summary">{{ dashboardFilterSummary }}</span>
        </el-card>

        <el-row :gutter="14" class="metric-row">
          <el-col :xs="24" :sm="8">
            <el-statistic title="打印机" :value="printerSummary.total" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="在线" :value="printerSummary.online" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="打印中" :value="printerSummary.printing" />
          </el-col>
        </el-row>

        <div class="printer-list-frame" v-loading="loadingPrinters">
          <div class="printer-list-grid">
            <div
              v-for="printer in filteredDashboardPrinters"
              :key="printer.serial"
              class="printer-list-item"
              :class="{ focused: focusedDashboardSerial === printer.serial }"
              :data-printer-serial="printer.serial"
            >
              <el-card class="printer-card printer-control-card" shadow="hover">
              <template #header>
                <div class="card-head">
                  <div class="printer-title">
                    <strong>{{ printer.name || displaySerial(printer.serial) }}</strong>
                    <small class="printer-meta-line">
                      <span class="printer-model-pill">{{ printer.model || '未知机型' }}</span>
                      <button class="serial-mask-button" type="button" :title="serialToggleTitle(printer.serial)" @click.stop="toggleSerialReveal(printer.serial)">
                        {{ displaySerial(printer.serial) }}
                      </button>
                    </small>
                  </div>
                  <div class="printer-tags">
                    <el-button class="group-chip-button" size="small" :icon="Edit" @click="openGroupDialog(printer)">
                      {{ printer.machine_group || '未分组' }}
                    </el-button>
                    <el-tooltip
                      :disabled="printer.online || !offlineReason(printer)"
                      :content="offlineReason(printer)"
                      placement="top"
                    >
                      <el-tag :type="printer.online ? 'success' : 'danger'" effect="light">
                        <el-icon v-if="!printer.online"><CloseBold /></el-icon>
                        {{ printer.online ? '在线' : '未知/离线' }}
                      </el-tag>
                    </el-tooltip>
                    <el-tag effect="plain">{{ printer.connection?.label || '待同步' }}</el-tag>
                  </div>
                </div>
              </template>

              <section class="snapshot-panel">
                <button v-if="snapshotUrl(printer)" class="snapshot-button" type="button" @click="openVideo(printer)">
                  <img class="snapshot-image" :src="snapshotUrl(printer)" alt="摄像头静态帧" decoding="async" loading="lazy" />
                  <span
                    v-if="cloudCameraEligible(printer)"
                    class="cloud-camera-source-pill"
                    :class="`is-${cloudSnapshotStates[printer.serial] || 'idle'}`"
                  >
                    {{ cloudSnapshotStates[printer.serial] === 'reconnecting' ? '重连中' : cloudSnapshotStates[printer.serial] === 'failed' ? '刷新失败' : '云画面' }}
                  </span>
                </button>
                <button
                  v-else
                  class="snapshot-empty"
                  :class="{ 'is-cloud-clickable': printerLiveVideoAvailable(printer) }"
                  type="button"
                  :disabled="!printerLiveVideoAvailable(printer)"
                  @click="openVideo(printer)"
                >
                  <el-icon :class="{ 'is-loading': ['connecting', 'reconnecting'].includes(cloudSnapshotStates[printer.serial]) }"><VideoCamera /></el-icon>
                  <span>{{ printer.online ? (cloudCameraEligible(printer) ? '仅云 MQTT' : '摄像头待连接') : '离线' }}</span>
                  <small>{{ cloudCameraEligible(printer) ? cloudSnapshotStatusText(printer) : (offlineReason(printer) || '跳过摄像头') }}</small>
                </button>
                <span class="snapshot-name">
                  <i class="snapshot-status-dot" :class="`snapshot-status-${printerStatusKind(printer)}`" aria-hidden="true"></i>
                  <span class="snapshot-name-text">{{ printer.name || displaySerial(printer.serial) }}</span>
                </span>
              </section>

              <section class="printer-main-panel">
                <div class="job-line">
                  <strong :title="printer.job?.raw_name || printer.job?.file || printer.job?.name || '未打印'">{{ printer.job?.name || '未打印' }}</strong>
                  <div class="job-line-actions">
                    <button
                      class="job-axis-control-pill"
                      type="button"
                      :class="{ 'is-disabled': Boolean(axisControlDisabledReason(printer)) }"
                      :title="axisControlDisabledReason(printer) || '打开 XYZ 轴控制与实时画面'"
                      @click.stop="openAxisControl(printer)"
                    >
                      <el-icon><Aim /></el-icon>
                      XYZ 控制
                    </button>
                    <button
                      class="job-cloud-print-pill"
                      :class="{ 'is-disabled': Boolean(cloudPrintPrinterBlockReason(printer)) }"
                      type="button"
                      :disabled="Boolean(cloudPrintPrinterBlockReason(printer))"
                      :title="cloudPrintPrinterBlockReason(printer) || '上传已切片 3MF 并通过拓竹云打印'"
                      @click.stop="openCloudPrintDialog(printer)"
                    >
                      <el-icon><Upload /></el-icon>
                      {{ printer.print_block_reason ? '不支持云打印' : '云打印' }}
                    </button>
                    <button
                      class="job-cloud-history-pill"
                      type="button"
                      title="查看这台打印机的拓竹云任务历史"
                      @click.stop="openCloudTaskHistory(printer)"
                    >
                      <el-icon><Clock /></el-icon>
                      云历史
                    </button>
                    <span class="print-status-pill" :class="`status-${printerStatusKind(printer)}`">
                      {{ printerStatusLabel(printer) }}
                    </span>
                  </div>
                </div>
                <div class="job-progress-frame">
                  <div v-if="printer.online && printer.job?.active" class="job-visual-plus">
                    <button
                      class="job-thumb-button"
                      type="button"
                      @click="openPreview(printer.job?.name || '当前模型', printerJobThumbnail(printer), `${printer.name || displaySerial(printer.serial)} · ${printer.job?.progress || 0}%`)"
                    >
                      <el-image :src="printerJobThumbnail(printer)" fit="contain" lazy />
                    </button>
                    <div class="job-visual-meta">
                      <div class="job-progress-head">
                        <strong>{{ printer.job?.progress || 0 }}%</strong>
                        <span class="job-layer-pill">
                          层 {{ printer.job?.current_layer || 0 }}/{{ printer.job?.total_layers || 0 }} · 剩余 {{ printer.job?.remaining_minutes || 0 }} 分钟
                        </span>
                        <span v-if="jobStartedLabel(printer)" class="job-started-pill" :title="jobStartedTitle(printer)">
                          <el-icon><Clock /></el-icon>{{ jobStartedLabel(printer) }}
                        </span>
                      </div>
                      <small>{{ printer.job?.type || '未知类型' }}</small>
                      <div class="job-meta-pills">
                        <span
                          v-for="pill in jobMetaPills(printer)"
                          :key="pill.key"
                          class="job-meta-pill"
                          :class="pill.className"
                          :title="pill.title || pill.label"
                        >
                          {{ pill.label }}
                        </span>
                      </div>
                    </div>
                  </div>
                  <div v-else class="job-visual-plus job-visual-idle">
                    <div class="job-thumb-button job-thumb-placeholder" aria-hidden="true">
                      <el-icon><Collection /></el-icon>
                    </div>
                    <div class="job-visual-meta">
                      <div class="job-progress-head">
                        <strong>0%</strong>
                        <span class="job-layer-pill">等待任务 · 空闲</span>
                      </div>
                      <small>{{ printer.online ? '未打印' : '离线' }}</small>
                      <div class="job-meta-pills">
                        <span class="job-meta-pill job-meta-muted">无当前模型</span>
                      </div>
                    </div>
                  </div>
                  <el-progress :percentage="Number(printer.job?.progress || 0)" :stroke-width="10" />
                </div>

                <div class="connect-panel">
                  <div class="connect-chip connect-chip-ip" :class="{ offline: !printer.online, muted: printer.online && !printer.host }">
                    <span><el-icon><Connection /></el-icon>IP</span>
                    <strong>{{ printer.online ? (printer.host || '待同步') : '离线' }}</strong>
                  </div>
                  <button class="connect-chip bed-type-connect-chip" type="button" @click="openBedTypeDialog(printer)">
                    <span><el-icon><Edit /></el-icon>打印板</span>
                    <strong>{{ printer.bed_type ? bedTypeLabel(printer.bed_type) : '未维护' }}</strong>
                  </button>
                  <div class="connect-chip connect-chip-mqtt" :class="{ ok: printer.local_mqtt_enabled, muted: printer.online && !printer.local_mqtt_enabled, offline: !printer.online }">
                    <span><el-icon><Monitor /></el-icon>本地 MQTT</span>
                    <strong>{{ printer.local_mqtt_enabled ? '已连接' : '未连接' }}</strong>
                  </div>
                  <div class="connect-chip connect-chip-nozzle nozzle">
                    <span><el-icon><Operation /></el-icon>喷嘴</span>
                    <strong>{{ printer.nozzle?.type_label || printer.nozzle?.type || '未知' }} {{ printer.nozzle?.diameter || '-' }}mm</strong>
                  </div>
                </div>
              </section>

              <div class="temp-row-plus">
                <div class="temp-chip temp-nozzle">
                  <span>喷嘴</span>
                  <strong>{{ printer.temperature?.nozzle ?? '-' }}/{{ printer.temperature?.nozzle_target ?? '-' }}°C</strong>
                </div>
                <div class="temp-chip temp-bed">
                  <span>热床</span>
                  <strong>{{ printer.temperature?.bed ?? '-' }}/{{ printer.temperature?.bed_target ?? '-' }}°C</strong>
                </div>
                <div class="temp-chip temp-speed">
                  <span>速度</span>
                  <strong>{{ printer.speed?.label || '未知' }} {{ printer.speed?.percent || 0 }}%</strong>
                </div>
                <div class="temp-chip temp-light" :class="{ on: printer.light?.on }">
                  <span>仓灯</span>
                  <strong>{{ printer.light?.on ? '开' : '关' }}</strong>
                </div>
              </div>

              <div class="fan-control-panel">
                <div v-for="fan in fanList(printer)" :key="fan.key" class="fan-control-chip">
                  <span class="fan-control-name">{{ fan.label }}</span>
                  <el-popover
                    :visible="fanEditorVisibleKey === fanEditorKey(printer, fan.key)"
                    trigger="manual"
                    placement="top"
                    width="220"
                    popper-class="fan-percent-popover"
                    @hide="closeFanEditor"
                  >
                    <div class="fan-percent-editor">
                      <span>自定义风扇百分比</span>
                      <el-input-number
                        v-model="fanEditorPercent"
                        :min="0"
                        :max="100"
                        :step="1"
                        controls-position="right"
                        @keydown.enter.stop.prevent="submitFanEditor"
                      />
                      <div class="fan-percent-editor-actions">
                        <el-button size="small" @click="closeFanEditor">取消</el-button>
                        <el-button size="small" type="primary" @click="submitFanEditor">保存</el-button>
                      </div>
                    </div>
                    <template #reference>
                      <button
                        class="fan-percent-pill"
                        type="button"
                        :disabled="!printer.online"
                        :title="printer.online ? '点击自定义风扇百分比' : '打印机离线，不能调整风扇'"
                        @click.stop="openFanEditor(printer, fan)"
                      >
                        <strong>{{ fan.known ? `${fan.percent || 0}%` : '未知' }}</strong>
                      </button>
                    </template>
                  </el-popover>
                  <div class="fan-control-actions">
                    <button
                      v-for="value in [0, 50, 100]"
                      :key="value"
                      type="button"
                      :class="{ active: fan.percent === value }"
                      :disabled="!printer.online || isActionLoading(printer, fanActionKey(fan.key, value))"
                      @click="setPrinterFan(printer, fan.key || '', value)"
                    >
                      {{ value }}
                    </button>
                  </div>
                </div>
              </div>

              <div class="control-row">
                <el-button
                  :icon="printer.light?.on ? Moon : Sunny"
                  :loading="isActionLoading(printer, printer.light?.on ? 'light-off' : 'light-on')"
                  @click="runPrinterCommand(printer, printer.light?.on ? 'light-off' : 'light-on')"
                >
                  {{ printer.light?.on ? '关灯' : '开灯' }}
                </el-button>
                <el-button
                  class="control-pause-button"
                  :class="`control-${pauseCommand(printer)}`"
                  :icon="pauseCommand(printer) === 'resume' ? VideoPlay : VideoPause"
                  :disabled="pauseDisabled(printer)"
                  :loading="isActionLoading(printer, pauseCommand(printer))"
                  @click="runPrinterCommand(printer, pauseCommand(printer))"
                >
                  {{ pauseLabel(printer) }}
                </el-button>
                <el-button :icon="HotWater" @click="openTemperatureDialog(printer)">调温</el-button>
                <el-button
                  class="control-stop-button"
                  :disabled="stopDisabled(printer)"
                  :icon="SwitchButton"
                  :loading="isActionLoading(printer, 'stop')"
                  @click="runPrinterCommand(printer, 'stop')"
                >
                  停止
                </el-button>
              </div>

              <el-segmented
                class="speed-segment"
                :model-value="printer.speed?.level || 0"
                :options="[
                  { label: '静音', value: 1 },
                  { label: '标准', value: 2 },
                  { label: '运动', value: 3 },
                  { label: '狂暴', value: 4 }
                ]"
                @change="(value: number) => setPrinterSpeed(printer, value)"
              />

              <div class="ams-panel-plus">
                <div class="subhead filament-subhead">
                  <span>耗材</span>
                  <span v-if="activeFilamentChannel(printer)" class="filament-active-pill">{{ activeFilamentChannel(printer) }}</span>
                </div>
                <template v-if="printer.ams_units?.length">
                  <section v-for="ams in printer.ams_units" :key="ams.id" class="ams-unit-plus">
                    <small>AMS {{ ams.id }} · {{ ams.temp || '-' }}°C · 湿度 {{ ams.humidity || '-' }}</small>
                    <div class="tray-grid-plus">
                      <div v-for="tray in ams.trays || []" :key="`${ams.id}-${tray.raw_id}`" class="tray-plus" :class="{ active: tray.active, filled: trayHasMaterial(tray) }">
                        <span class="tray-color" :style="{ background: tray.color || '#f8fafc' }"></span>
                        <span class="tray-title-row">
                          <strong>{{ tray.id }}</strong>
                          <span v-if="tray.active" class="tray-active-flag">使用中</span>
                        </span>
                        <em>{{ tray.type || '空槽' }}</em>
                        <small :title="trayTooltip(tray)">
                          <button
                            v-if="trayDisplayUsesColor(tray)"
                            :class="['color-code-button', colorCodeButtonClass(tray)]"
                            type="button"
                            :style="colorCodeButtonStyle(tray)"
                            title="编辑颜色中文映射"
                            @click.stop="openColorMappingDialog(tray)"
                          >
                            {{ colorDisplayText(tray) }}
                          </button>
                          <template v-else>{{ trayDisplayText(tray) }}</template>
                        </small>
                      </div>
                    </div>
                  </section>
                </template>
                <section v-if="printer.external_spool" class="external-spool-plus">
                  <small>{{ printer.external_spool.label || '外挂耗材' }}</small>
                  <div class="tray-plus external" :class="{ active: printer.external_spool.active, filled: trayHasMaterial(printer.external_spool) }">
                    <span class="tray-color" :style="{ background: printer.external_spool.color || '#f8fafc' }"></span>
                    <span class="tray-title-row">
                      <strong>{{ printer.external_spool.status || '外挂' }}</strong>
                      <span v-if="printer.external_spool.active" class="tray-active-flag">使用中</span>
                    </span>
                    <em>{{ printer.external_spool.type || '未知耗材' }}</em>
                    <small :title="trayTooltip(printer.external_spool)">
                      <button
                        v-if="trayDisplayUsesColor(printer.external_spool)"
                        :class="['color-code-button', colorCodeButtonClass(printer.external_spool)]"
                        type="button"
                        :style="colorCodeButtonStyle(printer.external_spool)"
                        title="编辑颜色中文映射"
                        @click.stop="openColorMappingDialog(printer.external_spool)"
                      >
                        {{ colorDisplayText(printer.external_spool) }}
                      </button>
                      <template v-else>{{ trayDisplayText(printer.external_spool) }}</template>
                    </small>
                  </div>
                </section>
                <div v-if="!printer.ams_units?.length && !printer.external_spool" class="muted-box">等待 MQTT 状态同步后显示耗材。</div>
              </div>

              <div v-if="printer.hms?.active" class="hms-detail-plus">
                <div class="hms-head-plus">
                  <strong>HMS 告警</strong>
                  <span>{{ printer.hms?.count || 0 }} 条</span>
                </div>
                <article v-for="(item, index) in printer.hms?.items || []" :key="item.hms_code || index" class="hms-item-plus" :class="{ editable: !hmsMessageKnown(item) }">
                  <code>{{ item.hms_code || '无 HMS code' }}</code>
                  <span :title="hmsChineseNote(item)">{{ hmsChineseNote(item) }}</span>
                  <el-tag size="small" round effect="light" :type="hmsMessageKnown(item) ? 'danger' : 'warning'">{{ hmsMessageSourceLabel(item) }}</el-tag>
                  <el-button
                    v-if="!hmsMessageKnown(item) && item.hms_code"
                    size="small"
                    round
                    type="danger"
                    plain
                    :icon="Edit"
                    @click.stop="openHmsMappingDialog(item)"
                  >
                    维护说明
                  </el-button>
                </article>
                <article v-if="!printer.hms?.items?.length" class="hms-item-plus">
                  <code>HMS</code>
                  <span>打印机上报 HMS 异常，但未返回错误码明细。</span>
                </article>
              </div>

              <div class="storage-panel-plus" :class="{ disabled: !printer.storage_enabled }">
                <div class="storage-head-plus">
                  <div>
                    <strong>存储卡模型</strong>
                    <small v-if="printer.storage_enabled">
                      {{ storagePanelSummary(printer) }}
                    </small>
                    <small v-if="printer.storage_enabled && storageState(printer.serial).last_read_at">
                      读取于 {{ storageState(printer.serial).last_read_at }}
                    </small>
                    <small v-if="!printer.storage_enabled">{{ printer.online ? '仅云 MQTT，跳过本地存储' : '离线，已隐藏缓存模型' }}</small>
                  </div>
                  <div class="storage-actions-plus">
                    <el-button
                      v-if="printer.storage_enabled"
                      size="small"
                      plain
                      :icon="storagePanelCollapsed(printer.serial) ? ArrowRight : ArrowDown"
                      @click="toggleStoragePanel(printer.serial)"
                    >
                      {{ storagePanelCollapsed(printer.serial) ? '展开' : '收起' }}
                    </el-button>
                    <template v-if="printer.storage_enabled && !storagePanelCollapsed(printer.serial)">
                      <el-segmented
                        :model-value="storageState(printer.serial).source"
                        :options="[
                          { label: 'Cache', value: 'cache' },
                          { label: 'SD 其他', value: 'sd' }
                        ]"
                        @change="(value: string) => loadStorageFiles(printer, { source: value === 'sd' ? 'sd' : 'cache' })"
                      />
                      <el-button size="small" :loading="storageState(printer.serial).loading" @click="loadStorageFiles(printer)">读取</el-button>
                      <el-button size="small" plain :loading="storageState(printer.serial).loading" @click="loadStorageFiles(printer, { force: true })">重扫</el-button>
                    </template>
                  </div>
                </div>
                <template v-if="printer.storage_enabled && !storagePanelCollapsed(printer.serial)">
                  <div class="storage-upload-row">
                    <el-upload
                      :auto-upload="false"
                      :show-file-list="false"
                      :accept="MODEL_UPLOAD_ACCEPT"
                      :on-change="(file: UploadFile) => uploadStorageFile(printer, file.raw)"
                    >
                      <el-button size="small" :icon="Upload" :loading="storageUploading[printer.serial]">上传 3MF</el-button>
                    </el-upload>
                    <el-tag v-if="storageState(printer.serial).last_error" type="danger" effect="plain">
                      {{ storageState(printer.serial).last_error }}
                    </el-tag>
                  </div>
                  <div class="storage-file-grid" v-loading="storageState(printer.serial).loading">
                    <article v-for="file in storageState(printer.serial).files" :key="file.path" class="storage-file-card">
                      <button
                        class="storage-thumb-plus"
                        type="button"
                        @click="openPreview(file.name || file.path || '模型预览', storageThumbnail(printer, file), [file.path, file.size_label, file.modified, printTimeLabel(file), filamentUsageLabel(file)].filter(Boolean).join(' · '))"
                      >
                        <el-image :src="storageThumbnail(printer, file)" fit="contain" lazy />
                      </button>
                      <div class="storage-file-info">
                        <strong :title="file.name || file.path">{{ file.name || file.path || '未命名模型' }}</strong>
                        <small>{{ file.kind || '3MF' }} · {{ file.size_label || '未知大小' }} · {{ file.modified || '' }}</small>
                        <small>喷嘴 {{ file.nozzle?.label || file.nozzle?.diameter || '未知' }} · {{ bedTypeLabel(file.bed_type) }}</small>
                        <span class="storage-plate-pill" :title="file.plate_gcode || '未解析到 plate gcode'">{{ plateNumberLabel(file.plate_gcode) }}</span>
                        <span v-for="pill in printTimePills(file)" :key="`${file.path}-time-${pill.key}`" class="meta-pill meta-pill-time" :title="pill.label">{{ pill.label }}</span>
                        <span class="meta-pill meta-pill-usage" :title="filamentUsageTitle(file) || filamentUsageDisplay(file)">{{ filamentUsageDisplay(file) }}</span>
                        <div class="storage-status-tags">
                          <el-tag size="small" :type="storagePrintMatchState(printer, file).type" effect="light" round>
                            {{ storagePrintMatchState(printer, file).label }}
                          </el-tag>
                          <el-tag v-if="file.suspicious_name" size="small" type="warning" effect="plain">
                            文件名建议简化
                          </el-tag>
                        </div>
                        <div class="storage-filament-tags">
                          <el-tooltip
                            v-for="(filament, index) in file.filaments || []"
                            :key="`${file.path}-${index}`"
                            placement="top"
                            :content="filamentTooltip(filament)"
                          >
                            <el-tag size="small" effect="plain">
                              {{ filament.type || '未知材质' }}
                            </el-tag>
                          </el-tooltip>
                        </div>
                      </div>
                      <div class="storage-file-actions">
                        <el-button class="storage-action-button storage-print-button" size="small" type="primary" plain :title="printer.print_block_reason" :disabled="!storageFileCanPrint(printer, file)" @click="openStoragePrintDialog(printer, file)">打印</el-button>
                        <el-dropdown trigger="click" placement="bottom-end" @command="(command: string) => handleStorageExport(command, printer, file)">
                          <el-button class="storage-action-button storage-export-button" size="small" :icon="Download" :loading="storageExporting[storageExportKey(printer, file)]">
                            导出<el-icon class="storage-export-arrow"><ArrowDown /></el-icon>
                          </el-button>
                          <template #dropdown>
                            <el-dropdown-menu>
                              <el-dropdown-item command="download" :icon="Download">下载 3MF 文件</el-dropdown-item>
                              <el-dropdown-item command="library" :icon="Collection">导出到模型库</el-dropdown-item>
                            </el-dropdown-menu>
                          </template>
                        </el-dropdown>
                        <el-button
                          v-if="String(file.path || '').toLowerCase().startsWith('cache/')"
                          class="storage-action-button storage-delete-button"
                          size="small"
                          type="danger"
                          plain
                          @click="deleteStorageFile(printer, file)"
                        >
                          删除
                        </el-button>
                      </div>
                    </article>
                    <el-empty v-if="!storageState(printer.serial).files.length && !storageState(printer.serial).loading" :description="`${storageSourceLabel(storageState(printer.serial).source)}暂无模型`" />
                  </div>
                  <div class="storage-more-plus" v-if="storageState(printer.serial).has_more">
                    <el-button size="small" :loading="storageState(printer.serial).loading" @click="loadStorageFiles(printer, { append: true })">加载更多</el-button>
                  </div>
                </template>
                <div v-else-if="printer.storage_enabled" class="storage-collapsed-box">
                  <strong>{{ storageCollapsedSummary(printer) }}</strong>
                </div>
                <div v-else class="muted-box">{{ printer.online ? '本地 MQTT 未连接，暂不读取存储卡模型。' : '打印机离线，缓存模型不展示。' }}</div>
              </div>

              <div class="status-actions-plus">
                <el-button size="small" :icon="Connection" :loading="isActionLoading(printer, 'cloud-status')" @click="refreshPrinter(printer, 'cloud-status')">云状态/IP</el-button>
                <el-button size="small" :icon="Monitor" :loading="isActionLoading(printer, 'local-status')" @click="refreshPrinter(printer, 'local-status')">本地 MQTT</el-button>
                <el-button size="small" :icon="VideoCamera" :disabled="!printerLiveVideoAvailable(printer)" @click="openVideo(printer)">实时视频</el-button>
                <el-button size="small" :icon="MagicStick" :disabled="!printerAiAnalysisEnabled(printer)" :loading="isActionLoading(printer, 'ai')" @click="analyzePrinterSnapshot(printer)">AI 快照</el-button>
                <el-button size="small" :icon="Refresh" :loading="isActionLoading(printer, 'refresh')" @click="refreshPrinter(printer, 'refresh')">刷新本机</el-button>
              </div>
              </el-card>
            </div>
            <div v-if="!filteredDashboardPrinters.length && !loadingPrinters" class="printer-list-empty">
              <el-empty :description="printers.length ? '当前筛选下没有匹配的打印机' : '还没有导入打印机'" />
            </div>
          </div>
        </div>

        <el-card class="events-card" shadow="never">
          <template #header>
            <div class="card-head">
              <strong>最近事件</strong>
              <div class="events-head-actions">
                <el-button size="small" :icon="Refresh" @click="loadPrinters">刷新事件</el-button>
                <el-button
                  size="small"
                  type="warning"
                  plain
                  :icon="eventsExpanded ? ArrowDown : ArrowRight"
                  @click="eventsExpanded = !eventsExpanded"
                >
                  {{ eventsExpanded ? '收起' : '展开' }}
                </el-button>
              </div>
            </div>
          </template>
          <div v-if="!eventsExpanded" class="events-collapsed">
            <strong>{{ events.length ? `${events.length} 条事件` : '暂无事件' }}</strong>
            <span>{{ events[0]?.created_at || '等待后台同步记录' }}</span>
          </div>
          <div v-else class="events-list">
            <article v-for="event in events" :key="event.id || `${event.serial}-${event.created_at}`" class="event-row">
              <strong>{{ event.kind || 'event' }}</strong>
              <span>
                <button
                  v-if="event.serial"
                  class="serial-mask-button"
                  type="button"
                  :title="serialToggleTitle(event.serial)"
                  @click.stop="toggleSerialReveal(event.serial)"
                >
                  {{ displaySerial(event.serial) }}
                </button>
                <template v-else>system</template>
              </span>
              <em>{{ event.message || '-' }}</em>
              <small>{{ event.created_at || '' }}</small>
            </article>
            <el-empty v-if="!events.length" description="暂无事件" />
          </div>
        </el-card>

        <el-card class="camera-card" shadow="never">
          <template #header>
            <div class="card-head">
              <strong>摄像头连接</strong>
              <el-button size="small" :icon="Refresh" :loading="loadingCameras" @click="loadCameraStatus">刷新</el-button>
            </div>
          </template>
          <div class="camera-status-list">
            <article
              v-for="camera in cameraStatuses"
              :key="camera.serial || camera.host"
              class="camera-status-row"
              :class="{ failed: camera.last_error, running: camera.running }"
            >
              <strong v-if="printerNameOnlyForSerial(camera.serial)">{{ printerNameOnlyForSerial(camera.serial) }}</strong>
              <button
                v-else-if="camera.serial"
                class="serial-mask-button"
                type="button"
                :title="serialToggleTitle(camera.serial)"
                @click.stop="toggleSerialReveal(camera.serial)"
              >
                {{ displaySerial(camera.serial) }}
              </button>
              <strong v-else>未知机器</strong>
              <el-tag size="small" :type="camera.running ? 'success' : 'info'" effect="light">
                {{ camera.running ? '运行中' : '已停止' }}
              </el-tag>
              <span>{{ camera.has_frame ? '已有画面' : '暂无画面' }}</span>
              <small>{{ camera.host || '无 IP' }} · {{ cameraFrameTime(camera.last_frame_at) }}</small>
              <em v-if="camera.last_error">{{ camera.last_error }}</em>
            </article>
            <el-empty v-if="!cameraStatuses.length && !loadingCameras" description="暂无摄像头连接" />
          </div>
        </el-card>
      </section>

      <section
        v-show="activeView === 'models'"
        class="workbench"
      >
        <div class="page-head">
          <div>
            <h1>模型库</h1>
            <el-button type="primary" link @click="openQueue()">后台下发队列 →</el-button>
          </div>
          <div class="page-actions">
            <input ref="modelImportInput" class="model-import-input" type="file" accept=".zip,application/zip" @change="handleModelImportFile">
            <el-button class="model-head-action import" :icon="Upload" :loading="modelImportPreviewLoading || importingModels" @click="triggerModelImport">导入模型包</el-button>
            <el-dropdown trigger="click" @command="exportAllModels">
              <el-button class="model-head-action all" :icon="Download" :loading="exportingModels" :disabled="!models.length">
                导出全部<el-icon class="model-export-arrow"><ArrowDown /></el-icon>
              </el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="bundle">完整模型包</el-dropdown-item>
                  <el-dropdown-item command="3mf">仅 3MF 文件</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <el-button
              class="model-head-action mode"
              :class="{ active: modelExportMode }"
              type="primary"
              plain
              :icon="Download"
              :disabled="!models.length"
              @click="setModelExportMode(!modelExportMode)"
            >
              {{ modelExportMode ? '退出导出' : '模型导出' }}
            </el-button>
            <el-dropdown v-if="modelExportMode" trigger="click" @command="exportSelectedModels">
              <el-button
                class="model-head-action selected-export"
                type="primary"
                plain
                :icon="Download"
                :loading="exportingModels"
                :disabled="!selectedModelIdList.length"
              >
                导出选中 {{ selectedModelIdList.length || '' }}<el-icon class="model-export-arrow"><ArrowDown /></el-icon>
              </el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="bundle">完整模型包</el-dropdown-item>
                  <el-dropdown-item command="3mf">仅 3MF 文件</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <el-button class="model-head-action refresh" :icon="Refresh" :loading="loadingModels" @click="loadModels">刷新列表</el-button>
            <el-button class="model-head-action collection-create" :icon="Collection" @click="openCollectionDialog()">新建合集</el-button>
          </div>
        </div>

        <el-row :gutter="14" class="metric-row">
          <el-col :xs="24" :sm="8">
            <el-statistic title="模型" :value="modelSummary.total" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="版本" :value="modelSummary.versions" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="成功打印" :value="modelSummary.success" />
          </el-col>
        </el-row>

        <el-card class="toolbar-card model-toolbar-plus" shadow="never">
          <el-input
            v-model="modelQuery"
            clearable
            class="query-input"
            placeholder="搜索模型名称"
            :prefix-icon="Search"
            @keyup.enter="loadModels"
          />
          <el-select v-model="selectedGroups" class="model-filter-select" multiple collapse-tags collapse-tags-tooltip clearable placeholder="分组">
            <el-option v-for="group in groups" :key="group.name" :label="`${group.name} (${group.count})`" :value="group.name" />
          </el-select>
          <el-select v-model="selectedTags" class="model-filter-select" multiple collapse-tags collapse-tags-tooltip clearable placeholder="标签">
            <el-option v-for="tag in tags" :key="tag.name" :label="`${tag.name} (${tag.count})`" :value="tag.name" />
          </el-select>
          <el-select v-model="modelSort" class="sort-select" placeholder="排序">
            <el-option label="最近更新" value="updated_desc" />
            <el-option label="最近创建" value="created_desc" />
            <el-option label="名称 A-Z" value="name_asc" />
            <el-option label="成功打印多" value="success_desc" />
            <el-option label="版本多" value="versions_desc" />
          </el-select>
          <el-button class="model-toolbar-action search" type="primary" :icon="Search" @click="loadModels">搜索</el-button>
          <el-button class="model-toolbar-action clear" :icon="CloseBold" @click="resetModelFilters">清空</el-button>
          <el-button v-if="modelExportMode" class="model-toolbar-action clear" @click="toggleVisibleModelSelection">全选/取消</el-button>
          <el-button class="model-toolbar-action create" type="primary" :icon="Plus" @click="openCreateModelDialog">新建模型</el-button>
          <span class="filter-summary">{{ modelFilterSummary }}</span>
        </el-card>

        <div class="model-scope-bar">
          <div class="model-scope-breadcrumb">
            <el-button v-if="activeCollection" class="scope-back" text :icon="ArrowRight" @click="leaveCollection">模型库</el-button>
            <span v-if="activeCollection" class="scope-divider">/</span>
            <strong>{{ activeCollection ? activeCollection.name : '模型合集' }}</strong>
            <span v-if="!activeCollection" class="scope-caption">{{ modelCollections.length }} 个合集 · 拖动模型卡片即可整理</span>
            <span v-else class="scope-caption">{{ Number(activeCollection.model_count || sortedModels.length) }} 个模型</span>
          </div>
          <el-button v-if="activeCollection" class="scope-back" text :icon="ArrowRight" @click="leaveCollection">返回模型库</el-button>
        </div>

        <div v-if="!activeCollection && modelCollections.length" class="collection-grid">
          <el-card
            v-for="collection in modelCollections"
            :key="collection.id"
            class="collection-card"
            :class="{ 'drop-target': collectionDropTargetId === collection.id }"
            shadow="hover"
            @click="enterCollection(collection)"
            @dragover.prevent="collectionDropTargetId = collection.id"
            @dragleave="collectionDropTargetId = null"
            @drop.prevent="moveDraggedModel(collection)"
          >
            <div class="collection-card-head">
              <div class="collection-title"><el-icon><Collection /></el-icon><strong>{{ collection.name }}</strong></div>
              <el-dropdown trigger="click" @command="handleCollectionCommand($event, collection)">
                <el-button class="collection-menu-button" text @click.stop>•••</el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="edit" :icon="Edit">编辑合集</el-dropdown-item>
                    <el-dropdown-item command="delete" :icon="Delete">删除合集</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
            <div class="collection-preview-grid">
              <template v-for="slot in 4" :key="`${collection.id}-${slot}`">
                <div v-if="collectionPreviewThumbnail(collection, slot - 1)" class="collection-preview-cell">
                  <el-image :src="collectionPreviewThumbnail(collection, slot - 1)" fit="contain" />
                </div>
                <div v-else class="collection-preview-cell empty"><el-icon><Collection /></el-icon></div>
              </template>
            </div>
            <div class="collection-card-foot">
              <span>{{ Number(collection.model_count || 0) }} 个模型</span>
              <el-tag round effect="plain">打开合集 <el-icon><ArrowRight /></el-icon></el-tag>
            </div>
          </el-card>
        </div>

        <el-row :gutter="14" v-loading="loadingModels">
          <el-col v-for="model in pagedModels" :key="model.id" :xs="24" :sm="12" :lg="6">
            <el-card
              class="model-card-plus"
              :draggable="!modelExportMode"
              :class="{ 'export-mode': modelExportMode, selected: Boolean(selectedModelIds[model.id]) }"
              shadow="hover"
              @click="handleModelCardClick(model)"
              @dragstart="handleModelDragStart($event, model)"
              @dragend="handleModelDragEnd"
              @contextmenu.prevent.stop="openModelContextMenu($event, model)"
            >
              <div
                v-if="modelExportMode"
                class="model-export-mask"
                @click.stop="toggleModelSelected(model.id)"
              >
                <span class="model-export-check" :class="{ checked: Boolean(selectedModelIds[model.id]) }">
                  <el-icon v-if="selectedModelIds[model.id]"><CircleCheckFilled /></el-icon>
                  <span v-else></span>
                </span>
                <strong>{{ selectedModelIds[model.id] ? '已选择导出' : '点击选择导出' }}</strong>
                <small>{{ model.name || '未命名模型' }}</small>
              </div>
              <div
                class="model-cover plate-cover"
                @click.stop="!modelExportMode && showPlates(model.latest_version)"
              >
                <template v-if="!modelExportMode && (plateLists[Number(model.latest_version?.id)]?.length||0)>1"><button v-for="dir in [-1,1]" :key="dir" class="plate-step" :class="{next:dir>0}" :aria-label="dir>0?'下一盘':'上一盘'" @click.stop="stepPlate(model.latest_version,dir)">{{dir>0?'›':'‹'}}</button></template>
                <el-image v-if="modelThumbnail(model.latest_version)" :src="modelThumbnail(model.latest_version)" fit="contain" />
                <el-empty v-else :image-size="54" description="3MF" />
              </div>
              <strong>{{ model.name || '未命名模型' }}</strong>
              <div class="model-card-subline">
                <small>{{ model.group_name || '未分组' }} · v{{ model.latest_version?.version_no || 0 }}</small>
                <span v-if="modelCardMaterialLabel(model)" class="model-material-mini-pill" :title="modelCardMaterialLabel(model)">
                  {{ modelCardMaterialLabel(model) }}
                </span>
              </div>
              <span v-if="collectionName(model.collection_id)" class="model-collection-badge"><el-icon><Collection /></el-icon>{{ collectionName(model.collection_id) }}</span>
              <div class="model-version-hint">
                <div class="model-spec-pills" :title="modelCardTarget(model)">
                  <span v-for="pill in modelCardSpecPills({...model,latest_version:plateVersionData(model.latest_version)})" :key="`${model.id}-${pill.key}`" class="model-spec-pill" :class="pill.className">
                    {{ pill.label }}
                  </span>
                </div>
                <small :title="currentPlate(model.latest_version)?.reason">{{model.latest_version?plateSummary(model.latest_version):'暂无版本'}}</small>
                <div v-if="model.latest_version" class="model-card-meta-pills">
                  <span v-for="pill in printTimePills(plateVersionData(model.latest_version))" :key="`${model.id}-time-${pill.key}`" class="meta-pill meta-pill-time" :title="pill.label">{{ pill.label }}</span>
                  <span class="meta-pill meta-pill-usage" :title="filamentUsageTitle(plateVersionData(model.latest_version)) || filamentUsageDisplay(plateVersionData(model.latest_version))">{{ filamentUsageDisplay(plateVersionData(model.latest_version)) }}</span>
                </div>
              </div>
              <div class="tag-line">
                <el-tag v-for="tag in model.tags || []" :key="tag" size="small" effect="plain">{{ tag }}</el-tag>
              </div>
              <div class="model-foot">
                <span>成功 {{ Number(model.total_success_count || 0) }}</span>
                <span>失败 {{ Number(model.total_failed_count || 0) }}</span>
                <el-button v-if="!modelExportMode && model.latest_version" size="small" type="primary" plain :disabled="!currentPlate(model.latest_version)?.printable" @click.stop="prepareBatchPrint(model.latest_version)">打印当前盘</el-button>
              </div>
            </el-card>
          </el-col>
          <el-col v-if="!sortedModels.length && !loadingModels" :span="24">
            <el-empty :description="activeCollection ? '这个合集还没有模型，可从模型库拖入或在这里新建' : (modelCollections.length ? '未加入合集的模型为空，请进入合集查看' : '还没有匹配的模型')" />
          </el-col>
        </el-row>
        <Teleport to="body">
          <Transition name="model-context-menu-fade">
            <div
              v-if="modelContextMenu.visible && modelContextMenu.model"
              class="model-context-menu"
              :style="{ left: `${modelContextMenu.x}px`, top: `${modelContextMenu.y}px` }"
              role="menu"
              aria-label="模型合集操作"
              @click.stop
              @contextmenu.prevent
            >
              <button type="button" role="menuitem" @click="openMoveModelToCollectionDialog">
                <span class="model-context-menu-icon"><el-icon><FolderOpened /></el-icon></span>
                <span class="model-context-menu-copy">
                  <strong>{{ modelContextMenu.model.collection_id ? '移动到其他合集' : '移动到合集' }}</strong>
                  <small>选择一个合集收纳这个模型</small>
                </span>
              </button>
              <button v-if="activeCollection && modelContextMenu.model.collection_id" type="button" role="menuitem" @click="removeModelFromCurrentCollection">
                <span class="model-context-menu-icon danger"><el-icon><FolderRemove /></el-icon></span>
                <span class="model-context-menu-copy">
                  <strong>移出当前合集</strong>
                  <small>模型将回到未归类模型列表</small>
                </span>
              </button>
            </div>
          </Transition>
        </Teleport>
        <div v-if="sortedModels.length" class="model-pagination-wrap">
          <el-pagination
            v-model:current-page="modelPage"
            v-model:page-size="modelPageSize"
            background
            layout="total, sizes, prev, pager, next, jumper"
            :page-sizes="[12, 24, 48]"
            :total="sortedModels.length"
          />
        </div>
      </section>

      <section
        v-show="activeView === 'slicer'"
        class="workbench slicer-workbench"
      >
        <div class="page-head">
          <div>
            <h1>切片工作台</h1>
            <p>上传 3MF、STL、OBJ 创建草稿，后续在这里完成摆盘、参数和单盘切片导出。</p>
          </div>
          <div class="page-actions">
            <input ref="slicerUploadInput" class="model-import-input" type="file" accept=".3mf,.stl,.obj" @change="handleSlicerFileUpload">
            <el-button class="slicer-action" :icon="MagicStick" :loading="slicerDetecting" @click="detectSlicerBambuStudio">检测 CLI</el-button>
            <el-button class="slicer-action" :icon="Operation" @click="openSlicerSettings">路径设置</el-button>
            <el-button class="slicer-action" :type="slicerIncludeDeleted ? 'warning' : 'default'" :icon="RefreshRight" @click="slicerIncludeDeleted = !slicerIncludeDeleted">
              {{ slicerIncludeDeleted ? '隐藏回收站' : '显示回收站' }}
            </el-button>
            <el-button class="slicer-action" :icon="Refresh" :loading="slicerLoading" @click="loadSlicerWorkspace">刷新</el-button>
            <el-button class="slicer-action primary" type="primary" :icon="Upload" :loading="slicerUploading" @click="triggerSlicerUpload">新建草稿</el-button>
          </div>
        </div>

        <el-row :gutter="14" class="metric-row slicer-metrics">
          <el-col :xs="24" :sm="8">
            <el-statistic title="草稿" :value="slicerSummary.active" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="打印盘" :value="slicerSummary.plates" />
          </el-col>
          <el-col :xs="24" :sm="8">
            <el-statistic title="已切片" :value="slicerSummary.succeeded" />
          </el-col>
        </el-row>

        <section class="slicer-job-board" :class="{ collapsed: slicerRecentJobsCollapsed }">
          <div class="slicer-job-board-head">
            <div>
              <strong>最近切片任务</strong>
              <span>
                {{ slicerRecentJobsCollapsed
                  ? `已收起 · ${recentSlicerJobs.length} 条任务`
                  : (recentSlicerJobs.length ? `已加载 ${visibleRecentSlicerJobs.length} / ${recentSlicerJobs.length}` : '暂无任务') }}
              </span>
            </div>
            <div class="slicer-job-board-actions">
              <el-button round size="small" :icon="Refresh" :loading="slicerLoading" @click="loadSlicerWorkspace">刷新任务</el-button>
              <el-button
                class="slicer-job-collapse-button"
                round
                size="small"
                :icon="slicerRecentJobsCollapsed ? ArrowRight : ArrowDown"
                :aria-expanded="!slicerRecentJobsCollapsed"
                @click="toggleSlicerRecentJobsCollapsed"
              >
                {{ slicerRecentJobsCollapsed ? '展开' : '收起' }}
              </el-button>
            </div>
          </div>
          <div v-if="!slicerRecentJobsCollapsed && recentSlicerJobs.length" class="slicer-job-list" @scroll.passive="loadMoreRecentSlicerJobs">
            <article v-for="job in visibleRecentSlicerJobs" :key="job.id" class="slicer-job-row" :class="`status-${job.status || 'unknown'}`">
              <div class="slicer-job-status">
                <el-tag round effect="light" :type="slicerJobTagType(job.status)">
                  {{ slicerJobLabel(job.status) }}
                </el-tag>
                <span>#{{ job.id }}</span>
              </div>
              <div class="slicer-job-main">
                <strong>{{ slicerJobDraftName(job) }}</strong>
                <span>
                  {{ job.target_plate_id || 'plate_1' }} · {{ job.progress || 0 }}% · {{ slicerJobTime(job) }}
                </span>
                <small v-if="job.error_message">{{ job.error_message }}</small>
              </div>
              <div class="slicer-job-actions">
                <el-button v-if="slicerCanDownload(job)" size="small" round plain @click="openSlicerResult(job, slicerDraftForJob(job))">查看结果</el-button>
                <el-button v-else size="small" round plain @click="viewSlicerJobLog(job)">查看详情</el-button>
                <el-button size="small" round plain type="danger" :disabled="!slicerCanCancel(job)" @click="cancelSlicerJob(job)">取消</el-button>
              </div>
            </article>
            <div v-if="visibleRecentSlicerJobs.length < recentSlicerJobs.length" class="slicer-job-load-hint">继续向下滚动加载</div>
          </div>
          <el-empty v-else-if="!slicerRecentJobsCollapsed" :image-size="64" description="还没有切片任务" />
        </section>

        <div v-if="activeSlicerDraft && activeSlicerManifest" v-loading="slicerEditorLoading" class="slicer-editor-shell">
          <aside class="slicer-editor-side">
            <div class="slicer-editor-head">
              <el-button text :icon="ArrowLeft" @click="closeSlicerEditor">返回草稿</el-button>
              <strong>{{ activeSlicerDraft.name || '未命名草稿' }}</strong>
            </div>
            <div class="slicer-plate-tabs">
              <button
                v-for="plate in slicerPlates"
                :key="plate.id"
                type="button"
                :class="{ active: selectedSlicerPlateId === plate.id, 'drop-target': slicerDropTargetId === plate.id }"
                @dragover.prevent="markSlicerDropTarget(plate.id)"
                @drop.prevent="dropSlicerInstance($event, plate.id)"
                @click="selectSlicerPlate(plate.id)"
              >
                <strong>{{ plate.name || plate.id }}</strong>
                <span>{{ slicerPlateInstanceCount(plate.id) }} 个模型</span>
              </button>
            </div>
            <section class="slicer-instance-panel">
              <div class="slicer-panel-title">
                <strong>当前盘</strong>
                <span>{{ currentPlateInstances.length }}</span>
              </div>
              <button
                v-for="instance in currentPlateInstances"
                :key="instance.id"
                type="button"
                class="slicer-instance-row"
                :class="{ active: selectedSlicerInstanceId === instance.id, dragging: slicerDraggedInstanceId === instance.id }"
                draggable="true"
                @dragstart="beginSlicerInstanceDrag($event, instance.id)"
                @dragend="endSlicerInstanceDrag"
                @contextmenu.prevent.stop="openSlicerInstanceContextMenu($event, instance.id)"
                @click="selectedSlicerInstanceId = instance.id"
              >
                <span>{{ slicerInstanceName(instance) }}</span>
                <small>耗材 {{ Number(instance.filament_index || 0) + 1 }}</small>
              </button>
              <el-empty v-if="!currentPlateInstances.length" :image-size="54" description="当前盘为空" />
            </section>
            <section
              class="slicer-instance-panel slicer-staging-dropzone"
              :class="{ 'drop-target': slicerDropTargetId === '__staging__' }"
              @dragover.prevent="markSlicerDropTarget('__staging__')"
              @drop.prevent="dropSlicerInstance($event, '')"
            >
              <input
                ref="slicerAppendUploadInput"
                class="model-import-input"
                type="file"
                accept=".3mf,.stl,.obj"
                multiple
                @change="handleSlicerAppendUpload"
              >
              <div class="slicer-panel-title">
                <strong>待摆区</strong>
                <div class="slicer-panel-title-actions">
                  <span>{{ stagingInstances.length }}</span>
                  <el-tooltip content="上传模型到待摆区" placement="top">
                    <el-button
                      class="slicer-staging-upload"
                      circle
                      size="small"
                      :icon="Upload"
                      :loading="slicerAppendingSource"
                      aria-label="上传模型到待摆区"
                      @click="triggerSlicerAppendUpload"
                    />
                  </el-tooltip>
                </div>
              </div>
              <button
                v-for="instance in stagingInstances"
                :key="instance.id"
                type="button"
                class="slicer-instance-row staging"
                :class="{ dragging: slicerDraggedInstanceId === instance.id }"
                draggable="true"
                @dragstart="beginSlicerInstanceDrag($event, instance.id)"
                @dragend="endSlicerInstanceDrag"
                @contextmenu.prevent.stop="openSlicerInstanceContextMenu($event, instance.id)"
                @click="setSlicerInstancePlate(instance.id, selectedSlicerPlateId)"
              >
                <span>{{ slicerInstanceName(instance) }}</span>
                <small>加入当前盘</small>
              </button>
              <el-empty v-if="!stagingInstances.length" :image-size="54" description="待摆区为空" />
            </section>
          </aside>

          <main class="slicer-editor-stage">
            <div class="slicer-editor-toolbar">
              <div>
                <strong>{{ selectedSlicerPlateName() }}</strong>
                <span>Three.js 打印板预览</span>
                <span class="slicer-layout-status" :class="slicerLayoutValidation.state" :title="slicerLayoutValidation.issues.map((issue) => issue.message).join('\n')">
                  {{ slicerLayoutValidation.label }}
                </span>
              </div>
              <div class="slicer-editor-actions">
                <el-button round :loading="slicerSaving" @click="saveActiveSlicerDraft">保存草稿</el-button>
                <el-button round plain @click="autoArrangeCurrentPlate">自动摆盘</el-button>
                <el-button round plain @click="autoOrientCurrentPlate">自动朝向</el-button>
              </div>
            </div>
            <SlicerPlatePreview
              ref="slicerPreviewRef"
              :manifest="activeSlicerManifest"
              :plate-id="selectedSlicerPlateId"
              :selected-instance-id="selectedSlicerInstanceId"
              :invalid-instance-ids="invalidSlicerInstanceIds"
              @select-instance="selectedSlicerInstanceId = $event"
              @instance-contextmenu="openSlicerPreviewContextMenu"
              @transform-change="updateSlicerInstanceTransform"
              @bounds-change="updateSlicerInstanceBounds"
            />
            <div class="slicer-bottom-plates" aria-label="打印盘切换">
              <button
                v-for="plate in slicerPlates"
                :key="`bottom-${plate.id}`"
                type="button"
                :class="{ active: selectedSlicerPlateId === plate.id, 'drop-target': slicerDropTargetId === plate.id }"
                @dragover.prevent="markSlicerDropTarget(plate.id)"
                @drop.prevent="dropSlicerInstance($event, plate.id)"
                @click="selectSlicerPlate(plate.id)"
              >
                <strong>{{ plate.name || plate.id }}</strong>
                <span>{{ slicerPlateInstanceCount(plate.id) }}</span>
              </button>
            </div>
          </main>

          <aside class="slicer-editor-side right">
            <section class="slicer-params-panel slicer-config-panel">
              <div class="slicer-config-head">
                <div>
                  <strong>切片参数</strong>
                  <span>{{ slicerJobLabel(activeSlicerJob()?.status) }}</span>
                </div>
                <el-tooltip content="刷新预设" placement="top">
                  <el-button circle size="small" :icon="Refresh" :loading="slicerPresetLoading" aria-label="刷新预设" @click="loadSlicerPresets" />
                </el-tooltip>
              </div>

              <el-tabs v-model="slicerParamTab" stretch class="slicer-param-tabs">
                <el-tab-pane label="预设" name="preset">
                  <div class="slicer-param-tab-body">
                    <label>
                      <span>打印机预设</span>
                      <el-select v-model="activeSlicerManifest.presets.printer" placeholder="选择或输入打印机预设" filterable allow-create default-first-option clearable :loading="slicerPresetLoading" @change="onSlicerMachinePresetChange">
                        <el-option
                          v-for="item in slicerPresetOptions('machines')"
                          :key="item.path || item.name"
                          :label="slicerPresetLabel(item)"
                          :value="item.name || item.path"
                        />
                      </el-select>
                    </label>
                    <label>
                      <span>工艺预设</span>
                      <el-select v-model="activeSlicerManifest.presets.process" popper-class="slicer-preset-popper" placeholder="选择或输入工艺预设" filterable allow-create default-first-option clearable :loading="slicerPresetLoading" @change="onSlicerProcessPresetChange">
                        <el-option-group v-for="group in slicerPresetOptionGroups('processes')" :key="group.key" :label="group.label">
                          <el-option
                            v-for="item in group.items"
                            :key="item.path || item.name"
                            :label="slicerGroupedPresetLabel(item)"
                            :value="item.name || item.path"
                          />
                        </el-option-group>
                      </el-select>
                    </label>
                    <label>
                      <span>耗材预设</span>
                      <el-select v-model="activeSlicerManifest.presets.filaments" popper-class="slicer-preset-popper" placeholder="选择或输入耗材预设" multiple filterable allow-create default-first-option clearable :loading="slicerPresetLoading">
                        <el-option-group v-for="group in slicerPresetOptionGroups('filaments')" :key="group.key" :label="group.label">
                          <el-option
                            v-for="item in group.items"
                            :key="item.path || item.name"
                            :label="slicerGroupedPresetLabel(item)"
                            :value="item.name || item.path"
                          />
                        </el-option-group>
                      </el-select>
                    </label>
                    <label>
                      <span>打印板</span>
                      <el-select v-model="activeSlicerManifest.slice_params.bed_type" placeholder="选择打印板" clearable>
                        <el-option label="纹理 PEI 板" value="textured_plate" />
                        <el-option label="光面 PEI 板" value="smooth_pei_plate" />
                        <el-option label="高温板" value="hot_plate" />
                        <el-option label="工程板" value="eng_plate" />
                        <el-option label="SuperTack 板" value="supertack_plate" />
                      </el-select>
                    </label>
                  </div>
                </el-tab-pane>

                <el-tab-pane label="质量" name="quality">
                  <div class="slicer-param-tab-body">
                    <label>
                      <span>层高 · mm</span>
                      <el-input v-model="activeSlicerManifest.slice_params.layer_height" placeholder="0.20" />
                    </label>
                    <label>
                      <span>填充比例</span>
                      <el-input v-model="activeSlicerManifest.slice_params.infill_sparse_density" placeholder="15%" />
                    </label>
                  </div>
                </el-tab-pane>

                <el-tab-pane label="支撑" name="support">
                  <div class="slicer-param-tab-body">
                    <div class="slicer-setting-toggle">
                      <strong>开启支撑</strong>
                      <el-switch v-model="activeSlicerManifest.slice_params.support_enable" @change="onSlicerSupportEnableChange" />
                    </div>
                    <div class="slicer-support-mode" :class="{ 'is-disabled': !activeSlicerManifest.slice_params.support_enable }">
                      <div class="slicer-support-mode-head">
                        <strong>支撑类型</strong>
                        <el-tag v-if="slicerSupportTypeIsManual()" size="small" type="warning" effect="plain">涂绘待支持</el-tag>
                      </div>
                      <el-radio-group
                        v-model="activeSlicerManifest.slice_params.support_type"
                        class="slicer-support-type-grid"
                        :disabled="!activeSlicerManifest.slice_params.support_enable"
                      >
                        <el-radio-button value="normal(auto)">普通（自动）</el-radio-button>
                        <el-radio-button value="tree(auto)">树状（自动）</el-radio-button>
                        <el-radio-button value="normal(manual)">普通（手动）</el-radio-button>
                        <el-radio-button value="tree(manual)">树状（手动）</el-radio-button>
                      </el-radio-group>
                      <p v-if="slicerSupportTypeIsManual()" class="slicer-support-mode-note">
                        当前版本暂不提供模型涂绘；模型未包含手动支撑标记时，可能不会生成支撑。
                      </p>
                    </div>
                    <label>
                      <span>裙边</span>
                      <el-select v-model="activeSlicerManifest.slice_params.brim_type" placeholder="自动" clearable>
                        <el-option label="自动" value="auto" />
                        <el-option label="关闭" value="no_brim" />
                        <el-option label="外裙边" value="outer_only" />
                        <el-option label="内外裙边" value="outer_and_inner" />
                      </el-select>
                    </label>
                  </div>
                </el-tab-pane>

                <el-tab-pane label="摆盘" name="layout">
                  <div class="slicer-param-tab-body">
                    <label>
                      <span>打印顺序</span>
                      <el-select v-model="activeSlicerManifest.slice_params.print_sequence" placeholder="默认" clearable>
                        <el-option label="逐层打印" value="by_layer" />
                        <el-option label="逐个对象" value="by_object" />
                      </el-select>
                    </label>
                    <div class="slicer-setting-toggle">
                      <strong>切片时自动摆盘</strong>
                      <el-switch v-model="activeSlicerManifest.slice_params.auto_arrange" />
                    </div>
                    <div class="slicer-setting-toggle">
                      <strong>切片时自动朝向</strong>
                      <el-switch v-model="activeSlicerManifest.slice_params.auto_orient" />
                    </div>
                  </div>
                </el-tab-pane>
              </el-tabs>

              <div class="slicer-slice-actions">
                <el-button round type="warning" plain :loading="slicerActiveJobId === activeSlicerDraft.id" @click="runSlicerDryRun(activeSlicerDraft)">切片校验</el-button>
                <el-button round type="primary" :loading="slicerActiveJobId === activeSlicerDraft.id" @click="runSlicerSlice(activeSlicerDraft)">开始切片</el-button>
              </div>
              <div class="slicer-result-actions">
                <el-button round plain @click="openSlicerHistory(activeSlicerDraft)">切片历史</el-button>
                <el-button v-if="slicerCanCancel(activeSlicerJob())" round plain type="danger" @click="cancelSlicerJob(activeSlicerJob())">取消</el-button>
                <el-button round plain :disabled="!slicerCanDownload(activeSlicerJob())" @click="openSlicerResult(activeSlicerJob(), activeSlicerDraft)">查看最近结果</el-button>
              </div>
            </section>

            <section class="slicer-params-panel slicer-selected-model-panel">
              <div class="slicer-panel-title">
                <strong>选中模型</strong>
                <span>{{ selectedSlicerInstance ? '已选择' : '未选择' }}</span>
              </div>
              <template v-if="selectedSlicerInstance">
                <label>
                  <span>名称</span>
                  <el-input v-model="selectedSlicerInstance.name" />
                </label>
                <label>
                  <span>耗材通道</span>
                  <el-input-number v-model="selectedSlicerInstance.filament_index" :min="0" :max="15" />
                </label>
                <el-button class="slicer-model-staging-action" round plain :icon="FolderRemove" @click="setSlicerInstancePlate(selectedSlicerInstanceId, '')">移回待摆区</el-button>
              </template>
              <el-empty v-else :image-size="54" description="点击模型或左侧列表进行编辑" />
            </section>
          </aside>
        </div>

        <div v-else v-loading="slicerLoading" class="slicer-draft-grid">
          <el-card v-for="draft in slicerDrafts" :key="draft.id" class="slicer-draft-card" :class="{ deleted: draft.status === 'deleted' }" shadow="hover" @click="draft.status === 'deleted' ? undefined : openSlicerDraft(draft)">
            <div class="slicer-draft-visual">
              <img v-if="draft.thumbnail_url" :src="draft.thumbnail_url" alt="" @error="draft.thumbnail_url = ''">
              <el-icon><MagicStick /></el-icon>
              <span>{{ draft.plate_count || 1 }} 盘</span>
            </div>
            <div class="slicer-draft-main">
              <div class="slicer-draft-head">
                <strong :title="draft.name">{{ draft.name || '未命名草稿' }}</strong>
                <el-tag v-if="draft.status === 'deleted'" round effect="light" type="danger">回收站</el-tag>
                <el-tag v-else round effect="light" :type="slicerJobTagType(slicerJobForDraft(draft)?.status)">
                  {{ slicerJobLabel(slicerJobForDraft(draft)?.status) }}
                </el-tag>
              </div>
              <div class="slicer-draft-meta">
                <span>{{ draft.object_count || 0 }} 个对象</span>
                <span>层高 {{ draft.layer_height || '0.20' }}</span>
                <span>{{ draft.updated_at || '-' }}</span>
              </div>
              <div class="slicer-draft-presets">
                <span>{{ draft.printer_preset || '未选择机型' }}</span>
                <span>{{ draft.process_preset || '未选择工艺' }}</span>
              </div>
              <div v-if="slicerJobForDraft(draft)?.error_message" class="slicer-draft-error">
                {{ slicerJobForDraft(draft)?.error_message }}
              </div>
              <div class="slicer-draft-actions">
                <template v-if="draft.status === 'deleted'">
                  <el-button size="small" round type="primary" @click.stop="restoreSlicerDraft(draft)">恢复草稿</el-button>
                </template>
                <template v-else>
                  <el-button size="small" round @click.stop="openSlicerDraft(draft)">打开草稿</el-button>
                  <el-button size="small" round plain @click.stop="duplicateSlicerDraft(draft)">复制</el-button>
                  <el-button size="small" round plain @click.stop="openSlicerHistory(draft)">切片历史</el-button>
                  <el-button
                    size="small"
                    round
                    type="primary"
                    :loading="slicerActiveJobId === draft.id"
                    @click.stop="runSlicerSlice(draft)"
                  >
                    开始切片
                  </el-button>
                  <el-button size="small" round plain type="danger" :disabled="!slicerCanCancel(slicerJobForDraft(draft))" @click.stop="cancelSlicerJob(slicerJobForDraft(draft))">取消</el-button>
                  <el-button size="small" round plain type="danger" :icon="Delete" @click.stop="deleteSlicerDraft(draft)">删除</el-button>
                </template>
                <el-button
                  v-if="draft.status !== 'deleted'"
                  size="small"
                  round
                  type="warning"
                  :loading="slicerActiveJobId === draft.id"
                  @click.stop="runSlicerDryRun(draft)"
                >
                  切片校验
                </el-button>
              </div>
            </div>
          </el-card>
          <el-empty v-if="!slicerDrafts.length && !slicerLoading" description="还没有切片草稿，上传 3MF、STL 或 OBJ 开始" />
        </div>

        <Teleport to="body">
          <Transition name="model-context-menu-fade">
            <div
              v-if="slicerInstanceContextMenu.visible && slicerContextInstance"
              class="model-context-menu slicer-instance-context-menu"
              :style="{ left: `${slicerInstanceContextMenu.x}px`, top: `${slicerInstanceContextMenu.y}px` }"
              role="menu"
              aria-label="切片模型对象操作"
              @click.stop
              @contextmenu.prevent
            >
              <button v-if="slicerContextInstance.plate_id" type="button" role="menuitem" @click="moveSlicerContextInstanceToStaging">
                <span class="model-context-menu-icon"><el-icon><FolderRemove /></el-icon></span>
                <span class="model-context-menu-copy">
                  <strong>移到待摆区</strong>
                  <small>从当前打印盘移出，保留模型对象</small>
                </span>
              </button>
              <button type="button" role="menuitem" @click="deleteSlicerContextInstance">
                <span class="model-context-menu-icon danger"><el-icon><Delete /></el-icon></span>
                <span class="model-context-menu-copy">
                  <strong>删除模型对象</strong>
                  <small>从当前草稿中移除这个对象</small>
                </span>
              </button>
            </div>
          </Transition>
        </Teleport>

        <el-dialog v-model="slicerSettingsDialogVisible" title="切片执行设置" width="620px" align-center class="slicer-settings-dialog">
          <div class="slicer-settings-form">
            <label>
              <span>Bambu Studio CLI 路径</span>
              <el-input v-model="slicerSettingsForm.bambu_studio_bin" placeholder="/Applications/BambuStudio.app/Contents/MacOS/BambuStudio" />
            </label>
            <div class="slicer-settings-grid">
              <label>
                <span>自动保存延迟 ms</span>
                <el-input-number v-model="slicerSettingsForm.auto_save_delay_ms" :min="800" :step="200" />
              </label>
              <label>
                <span>切片超时秒</span>
                <el-input-number v-model="slicerSettingsForm.slice_timeout_seconds" :min="0" :step="60" />
              </label>
            </div>
          </div>
          <template #footer>
            <el-button round @click="slicerSettingsDialogVisible = false">取消</el-button>
            <el-button round type="primary" :loading="slicerSettingsSaving" @click="saveSlicerSettings">保存设置</el-button>
          </template>
        </el-dialog>

        <el-dialog v-model="slicerLogDialogVisible" :title="slicerLogTitle" width="760px" align-center class="slicer-log-dialog">
          <pre v-loading="slicerLogLoading" class="slicer-log-view">{{ slicerLogText }}</pre>
          <template #footer>
            <el-button round type="primary" @click="slicerLogDialogVisible = false">关闭</el-button>
          </template>
        </el-dialog>

        <el-dialog
          v-model="slicerHistoryDialogVisible"
          :title="`${slicerHistoryDraft?.name || '草稿'} · 切片历史`"
          width="820px"
          align-center
          class="slicer-history-dialog"
        >
          <div class="slicer-history-head">
            <p>仅保留最近 3 条任务日志与结果文件。</p>
            <el-button round size="small" :icon="Refresh" :loading="slicerHistoryLoading" @click="refreshSlicerHistory">刷新</el-button>
          </div>
          <div v-loading="slicerHistoryLoading" class="slicer-history-list">
            <article v-for="job in slicerHistoryJobs" :key="job.id" class="slicer-history-row" :class="`status-${job.status || 'unknown'}`">
              <div class="slicer-history-status">
                <el-tag round effect="light" :type="slicerJobTagType(job.status)">{{ slicerJobLabel(job.status) }}</el-tag>
                <span>#{{ job.id }}</span>
              </div>
              <div class="slicer-history-main">
                <strong>{{ job.target_plate_id || 'plate_1' }}</strong>
                <span>{{ slicerJobTime(job) }}</span>
                <small v-if="job.error_message">{{ job.error_message }}</small>
              </div>
              <div class="slicer-history-actions">
                <el-button round size="small" plain @click="viewSlicerJobLog(job)">日志</el-button>
                <el-button v-if="slicerCanDownload(job)" round size="small" type="primary" plain @click="openSlicerResult(job, slicerHistoryDraft)">结果</el-button>
                <el-button v-if="slicerCanCancel(job)" round size="small" type="danger" plain @click="cancelSlicerJob(job)">取消</el-button>
              </div>
            </article>
            <el-empty v-if="!slicerHistoryJobs.length && !slicerHistoryLoading" :image-size="64" description="这个草稿还没有切片记录" />
          </div>
        </el-dialog>

        <el-dialog
          v-model="slicerResultDialogVisible"
          title="切片结果"
          aria-label="切片结果"
          width="900px"
          align-center
          class="slicer-result-dialog"
          :show-close="!slicerResultLoading"
        >
          <template #header>
            <div class="slicer-result-dialog-head">
              <span class="slicer-result-success-icon"><el-icon><CircleCheckFilled /></el-icon></span>
              <div>
                <strong>切片结果已就绪</strong>
                <span>草稿默认保留，可继续调整并切其他打印盘</span>
              </div>
            </div>
          </template>
          <div v-loading="slicerResultLoading" class="slicer-result-dialog-body">
            <div class="slicer-result-overview">
              <div class="slicer-result-thumbnail">
                <img
                  v-if="slicerResultJob"
                  :src="`/api/slicer/jobs/${slicerResultJob.id}/thumbnail?v=${encodeURIComponent(slicerResultJob.finished_at || '')}`"
                  :alt="slicerResultFileName()"
                >
              </div>
              <div class="slicer-result-file">
                <el-tag round effect="light" type="success">可打印 G-code 3MF</el-tag>
                <h3>{{ slicerResultFileName() }}</h3>
                <span>{{ slicerResultSize() }} · {{ slicerResultJob?.target_plate_id || 'plate_1' }}</span>
                <code :title="slicerResultOutputPath()">{{ slicerResultOutputPath() || '未记录输出路径' }}</code>
              </div>
            </div>
            <div class="slicer-result-section">
              <strong>预设</strong>
              <div class="slicer-result-data-grid">
                <div v-for="item in slicerResultPresetRows()" :key="item.label">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
              </div>
            </div>
            <div class="slicer-result-section">
              <strong>切片参数</strong>
              <div class="slicer-result-param-grid">
                <div v-for="item in slicerResultParameterRows()" :key="item.label">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
              </div>
            </div>
          </div>
          <template #footer>
            <div class="slicer-result-dialog-footer">
              <el-button v-if="slicerResultDraft" round plain type="danger" @click="moveResultDraftToRecycle">移入回收站</el-button>
              <span />
              <el-button round @click="slicerResultDialogVisible = false">关闭</el-button>
              <el-button round :icon="Download" :disabled="!slicerCanDownload(slicerResultJob)" @click="downloadSlicerJob(slicerResultJob)">下载 3MF</el-button>
              <el-button round type="primary" :icon="Collection" :disabled="!slicerCanDownload(slicerResultJob)" @click="importSlicerJob(slicerResultJob, slicerResultDraft)">保存到模型库</el-button>
            </div>
          </template>
        </el-dialog>
      </section>

      <section
        v-show="activeView === 'account'"
        class="workbench"
      >
        <div class="page-head">
          <div>
            <h1>账号与导入</h1>
            <p>登录一次后会记录账号状态，并显示账号下的云端打印机。</p>
          </div>
          <div class="page-actions">
            <el-button :icon="Refresh" :loading="accountLoading" :disabled="!sessionInfo?.has_access_token" @click="loadCloudPrinters">刷新云端列表</el-button>
            <el-button type="primary" :icon="Key" @click="startRelogin">重新登录</el-button>
          </div>
        </div>

        <el-row :gutter="14">
          <el-col :xs="24" :lg="9">
            <el-card class="account-card" shadow="never">
              <template #header>
                <div class="card-head">
                  <strong>拓竹账号登录</strong>
                  <el-tag effect="plain">中国区</el-tag>
                </div>
              </template>
              <div v-if="!loginFormVisible && sessionInfo" class="cloud-session-plus">
                <strong>{{ headerSessionLabel }}</strong>
                <small>{{ sessionInfo.saved_at ? `记录于 ${sessionInfo.saved_at}` : '本机已保存云账号登录状态' }}</small>
                <div class="account-actions">
                  <el-button type="primary" :loading="accountLoading" @click="loadCloudPrinters">刷新云端打印机</el-button>
                  <el-button plain @click="startRelogin">换账号</el-button>
                </div>
              </div>
              <el-form v-else label-position="top">
                <el-form-item label="账号">
                  <el-input v-model="loginForm.account" placeholder="手机号或邮箱" autocomplete="username" />
                </el-form-item>
                <el-form-item v-if="loginStep === 'code'" label="验证码">
                  <el-input v-model="loginForm.code" placeholder="收到后填写" autocomplete="one-time-code" @keyup.enter="loginWithCode" />
                </el-form-item>
              </el-form>
              <div v-if="loginFormVisible" class="account-actions">
                <el-button v-if="loginStep === 'account'" type="primary" :loading="accountLoading" @click="sendCloudCode">发送验证码</el-button>
                <el-button v-else type="primary" :loading="accountLoading" @click="loginWithCode">登录</el-button>
                <el-button v-if="sessionInfo" @click="loginFormVisible = false">取消</el-button>
              </div>
              <el-alert v-if="loginStatus" :title="loginStatus" :type="loginStatusType" show-icon :closable="false" />
            </el-card>
            <el-card class="account-card cloud-account-manager" shadow="never">
              <template #header>
                <div class="card-head">
                  <strong>拓竹云账号管理</strong>
                  <el-button size="small" plain :loading="accountLoading" @click="loadCloudAccounts">刷新账号</el-button>
                </div>
              </template>
              <div v-if="cloudAccounts.length" class="cloud-account-list">
                <div
                  v-for="account in cloudAccounts"
                  :key="String(account.uid)"
                  class="cloud-account-row"
                  :class="{ active: account.active }"
                >
                  <span class="cloud-account-main">
                    <strong>{{ cloudAccountLabel(account) || `u_${account.uid}` }}</strong>
                    <small v-if="account.display_name">真实账号 {{ account.username || `u_${account.uid}` }}</small>
                    <small>UID {{ account.uid }} · 已绑定 {{ account.printer_count || 0 }} 台 · {{ account.saved_at || '未记录时间' }}</small>
                    <span v-if="aliasEditingUid === account.uid" class="cloud-alias-editor">
                      <el-input
                        v-model="aliasDraft"
                        size="small"
                        maxlength="80"
                        clearable
                        placeholder="例如 北京账号 / 工厂账号"
                        @keyup.enter="saveCloudAlias(account)"
                      />
                      <el-button size="small" type="primary" round :loading="aliasSaving" @click="saveCloudAlias(account)">保存</el-button>
                      <el-button size="small" round @click="cancelCloudAliasEdit">取消</el-button>
                    </span>
                  </span>
                  <el-tag v-if="account.active" type="success" effect="light">当前</el-tag>
                  <el-button size="small" round plain @click="startEditCloudAlias(account)">备注</el-button>
                  <el-button
                    v-if="!account.active"
                    size="small"
                    type="primary"
                    plain
                    :loading="switchingCloudUid === account.uid"
                    @click="switchCloudAccount(account)"
                  >
                    切换
                  </el-button>
                </div>
              </div>
              <el-empty v-else description="还没有保存拓竹云账号" />
            </el-card>
            <el-card class="account-card printer-debug-card" shadow="never">
              <template #header>
                <div class="card-head"><strong>打印机诊断模式</strong><el-switch :model-value="printerDebugEnabled" :loading="printerDebugSaving" @change="savePrinterDebugEnabled" /></div>
              </template>
              <p class="muted">记录设备 API 与关键 MQTT、存储、摄像头和 AI 操作的时间、结果及耗时；不保存请求正文、云端响应或凭据。每台设备最多保留 3000 条。</p>
              <el-select v-model="printerDebugSerial" filterable placeholder="选择设备查看日志" style="width:100%">
                <el-option v-for="printer in cloudPrinters.filter(item => item.imported)" :key="printer.serial" :label="`${printer.cloud_name || printer.name || printer.serial} · ${displaySerial(printer.serial)}`" :value="printer.serial" />
              </el-select>
              <div class="account-actions">
                <el-button :disabled="!printerDebugSerial" :loading="printerDebugLoading" @click="loadPrinterDebugLogs(printerDebugSerial)">读取设备日志</el-button>
                <el-button :disabled="!printerDebugLogs.length" :icon="CopyDocument" @click="copyPrinterDebugLogs">复制 JSON</el-button>
              </div>
              <small v-if="printerDebugLogs.length">{{ printerDebugLogs.length }} 条诊断记录</small>
            </el-card>
            <el-card class="account-card manual-add-card" shadow="never">
              <template #header>
                <div class="card-head">
                  <strong>手动添加打印机</strong>
                  <el-tag effect="plain">P1S</el-tag>
                </div>
              </template>
              <el-form label-position="top" class="manual-form">
                <el-form-item label="名称"><el-input v-model="manualForm.name" placeholder="例如 北京在保1850" /></el-form-item>
                <el-form-item label="Serial" required><el-input v-model="manualForm.serial" placeholder="01P..." /></el-form-item>
                <el-form-item label="型号"><el-input v-model="manualForm.model" placeholder="P1S" /></el-form-item>
                <el-form-item label="分组">
                  <el-select v-model="manualForm.machine_group" filterable allow-create default-first-option clearable placeholder="未分组">
                    <el-option v-for="group in dashboardGroups" :key="`manual-${group.name}`" :label="`${group.name} (${group.count})`" :value="group.name" />
                  </el-select>
                </el-form-item>
                <el-form-item label="IP" required><el-input v-model="manualForm.host" placeholder="192.168.x.x" /></el-form-item>
                <el-form-item label="Access Code" required><el-input v-model="manualForm.access_code" placeholder="打印机 Access Code" show-password /></el-form-item>
              </el-form>
              <div class="account-actions">
                <el-button type="primary" :loading="manualSaving" @click="addManualPrinter">添加打印机</el-button>
              </div>
            </el-card>
          </el-col>
          <el-col :xs="24" :lg="15">
            <el-card class="account-card" shadow="never" v-loading="accountLoading">
              <template #header>
                <div class="card-head">
                  <div>
                    <strong>导入打印机</strong>
                    <small>{{ cloudCache.refreshed_at ? `同步于 ${cloudCache.refreshed_at}` : '等待同步云端打印机' }}</small>
                  </div>
                  <div class="page-actions">
                    <el-button plain :disabled="!cloudImportStats.visibleUnimported" @click="toggleAllCloudPrinters">全选可见 / 取消</el-button>
                    <el-button type="success" :disabled="!selectedCloudSerials.length" @click="importSelectedPrinters">导入选中</el-button>
                    <el-button type="primary" plain :disabled="!cloudImportStats.unimported" @click="importAllCloudPrinters">
                      导入全部未导入
                    </el-button>
                  </div>
                </div>
              </template>
              <el-alert v-if="cloudCache.last_error" class="account-warning" :title="cloudCache.last_error" type="warning" show-icon :closable="false" />
              <div class="cloud-import-toolbar">
                <el-input v-model="cloudQuery" clearable :prefix-icon="Search" placeholder="搜索云端名称 / Serial / 型号" />
                <el-select v-model="cloudStatus" placeholder="状态">
                  <el-option label="全部" value="all" />
                  <el-option label="未导入" value="unimported" />
                  <el-option label="已导入" value="imported" />
                  <el-option label="在线" value="online" />
                  <el-option label="未知/离线" value="offline" />
                </el-select>
              </div>
              <div class="cloud-import-stats">
                <el-tag effect="plain">全部 {{ cloudImportStats.total }} 台</el-tag>
                <el-tag effect="plain">当前可见 {{ cloudImportStats.visible }} 台</el-tag>
                <el-tag type="primary" effect="light">未导入 {{ cloudImportStats.unimported }} 台</el-tag>
                <el-tag :type="cloudImportStats.selected ? 'success' : 'info'" effect="light">已选 {{ cloudImportStats.selected }} 台</el-tag>
              </div>
              <div class="cloud-printer-grid">
                <el-card v-for="cloudPrinter in filteredCloudPrinters" :key="cloudPrinter.serial" class="cloud-printer-card" shadow="hover">
                  <label class="cloud-printer-check">
                    <el-checkbox
                      :model-value="selectedCloudSerials.includes(cloudPrinter.serial)"
                      :disabled="cloudPrinter.imported"
                      @change="toggleCloudSelection(cloudPrinter.serial)"
                    />
                    <span class="cloud-printer-visual" aria-hidden="true">
                      <span class="printer-cabinet">
                        <span class="printer-window"></span>
                        <span class="printer-gantry"></span>
                      </span>
                      <span class="printer-base-line"></span>
                      <em>P1S</em>
                    </span>
                    <span class="cloud-printer-info">
                      <strong>{{ cloudPrinter.cloud_name || cloudPrinter.name || displaySerial(cloudPrinter.serial) }}</strong>
                      <small>
                        {{ cloudPrinter.model || 'P1S' }} ·
                        <button
                          class="serial-mask-button"
                          type="button"
                          :title="serialToggleTitle(cloudPrinter.serial)"
                          @click.stop.prevent="toggleSerialReveal(cloudPrinter.serial)"
                        >
                          {{ displaySerial(cloudPrinter.serial) }}
                        </button>
                      </small>
                      <el-tag size="small" :type="cloudPrinter.imported ? 'success' : cloudPrinter.online ? 'primary' : 'info'" effect="light">
                        {{ cloudPrinter.imported ? '已导入' : cloudPrinter.online ? '在线' : '未知/离线' }}
                      </el-tag>
                    </span>
                  </label>
                  <div class="cloud-printer-actions">
                    <el-button size="small" round :icon="Monitor" @click="openCloudPrinterDetail(cloudPrinter)">云详情</el-button>
                    <el-button
                      v-if="cloudPrinter.imported"
                      size="small"
                      round
                      plain
                      type="danger"
                      :icon="Delete"
                      :disabled="accountLoading"
                      @click="removeCloudPrinterBinding(cloudPrinter)"
                    >移除</el-button>
                    <el-button
                      class="cloud-printer-camera-probe"
                      size="small"
                      round
                      :icon="VideoCamera"
                      @click="openCloudCameraProbe(cloudPrinter)"
                    >
                      云摄像头检测
                    </el-button>
                  </div>
                </el-card>
                <el-empty v-if="!cloudPrinters.length" description="暂无云端打印机" />
                <el-empty v-else-if="!filteredCloudPrinters.length" description="当前筛选下没有云端打印机" />
              </div>
            </el-card>
          </el-col>
        </el-row>
      </section>
    </el-main>


    <el-dialog
      v-model="aiDetectionDialogVisible"
      class="ai-detection-dialog"
      width="min(640px, calc(100vw - 24px))"
      :close-on-click-modal="false"
      append-to-body
    >
      <template #header>
        <div class="drawer-title">
          <strong>AI 炒面检测</strong>
          <span>打印质量检测 · 飞书群机器人告警</span>
        </div>
      </template>
      <div class="ai-detection-form" v-loading="aiDetectionLoading">
        <div class="ai-detection-master">
          <div>
            <strong>自动巡检打印中的设备</strong>
            <span>后台独立运行，不依赖网页保持打开</span>
          </div>
          <el-switch v-model="aiDetectionForm.enabled" inline-prompt active-text="开" inactive-text="关" />
        </div>
        <el-form label-position="top">
          <div class="ai-detection-grid">
            <el-form-item label="视觉服务商">
              <el-select v-model="aiDetectionForm.vision_provider">
                <el-option label="小米 MiMo" value="xiaomi" />
                <el-option label="阿里云百炼 · 北京" value="qwen" />
              </el-select>
            </el-form-item>
            <el-form-item v-if="aiDetectionForm.vision_provider === 'qwen'" label="千问视觉模型">
              <el-select v-model="aiDetectionForm.qwen_model">
                <el-option label="Qwen3-VL Flash" value="qwen3-vl-flash" />
                <el-option label="Qwen3-VL Plus" value="qwen3-vl-plus" />
              </el-select>
            </el-form-item>
            <el-form-item v-else label="小米视觉模型">
              <el-select v-model="aiDetectionForm.xiaomi_model">
                <el-option label="MiMo v2.5" value="mimo-v2.5" />
              </el-select>
            </el-form-item>
            <el-form-item label="检测间隔">
              <el-select v-model="aiDetectionForm.check_interval_seconds">
                <el-option label="每 1 分钟" :value="60" />
                <el-option label="每 2 分钟" :value="120" />
                <el-option label="每 5 分钟" :value="300" />
                <el-option label="每 10 分钟" :value="600" />
              </el-select>
            </el-form-item>
          </div>
          <el-form-item v-if="aiDetectionForm.vision_provider === 'qwen'" label="百炼 API Key">
            <el-input v-model="aiDetectionForm.qwen_api_key" type="password" show-password autocomplete="new-password"
              :placeholder="aiDetectionConfigured?.has_qwen_api_key ? '已配置，留空保持不变' : '填写北京地域的百炼 API Key'"
              @input="aiDetectionForm.clear_qwen_api_key = false" />
          </el-form-item>
          <el-form-item v-else label="小米 API Key">
            <el-input
              v-model="aiDetectionForm.xiaomi_api_key"
              type="password"
              show-password
              autocomplete="new-password"
              :placeholder="aiDetectionConfigured?.has_xiaomi_api_key ? '已配置 ' + aiDetectionConfigured.xiaomi_api_key_masked + '，留空保持不变' : '填写 Xiaomi API Key'"
              @input="aiDetectionForm.clear_xiaomi_api_key = false"
            />
          </el-form-item>
          <el-form-item label="飞书群机器人 Webhook">
            <el-input
              v-model="aiDetectionForm.feishu_webhook_url"
              type="password"
              show-password
              autocomplete="off"
              :placeholder="aiDetectionConfigured?.has_feishu_webhook ? '已配置 ' + aiDetectionConfigured.feishu_webhook_masked + '，留空保持不变' : 'https://open.feishu.cn/open-apis/bot/v2/hook/...'"
              @input="aiDetectionForm.clear_feishu_webhook = false"
            >
              <template #append>
                <el-button :loading="aiDetectionTestingWebhook" @click="testAiDetectionWebhook">测试</el-button>
              </template>
            </el-input>
          </el-form-item>
          <div class="ai-detection-grid">
            <el-form-item label="告警置信度阈值">
              <el-slider v-model="aiDetectionForm.confidence_threshold" :min="0.5" :max="1" :step="0.05" show-input :show-input-controls="false" />
            </el-form-item>
            <el-form-item label="同任务重复告警冷却">
              <el-select v-model="aiDetectionForm.alert_cooldown_seconds">
                <el-option label="5 分钟" :value="300" />
                <el-option label="30 分钟" :value="1800" />
                <el-option label="1 小时" :value="3600" />
                <el-option label="仅低频提醒（24 小时）" :value="86400" />
              </el-select>
            </el-form-item>
          </div>
          <div class="ai-detection-grid">
            <el-form-item label="检测图片存储上限">
              <el-input-number
                v-model="aiDetectionForm.image_storage_max_mb"
                :min="256"
                :max="20480"
                :step="256"
                :step-strictly="false"
                controls-position="right"
              />
              <small class="ai-storage-usage" v-if="aiDetectionConfigured">
                已用 {{ formatAIDetectionBytes(aiDetectionConfigured.stored_image_bytes || 0) }} / {{ formatAIDetectionBytes(aiDetectionForm.image_storage_max_mb * 1024 * 1024) }}；达到上限时自动清理最早任务图片。
              </small>
            </el-form-item>
          </div>
          <div class="ai-detection-options">
            <el-checkbox v-model="aiDetectionForm.notify_suspect">“疑似炒面”也发送飞书提醒</el-checkbox>
            <el-checkbox v-if="aiDetectionForm.vision_provider === 'qwen' && aiDetectionConfigured?.has_qwen_api_key" v-model="aiDetectionForm.clear_qwen_api_key">清除已保存的百炼 Key</el-checkbox>
            <el-checkbox v-if="aiDetectionForm.vision_provider === 'xiaomi' && aiDetectionConfigured?.has_xiaomi_api_key" v-model="aiDetectionForm.clear_xiaomi_api_key">清除已保存的小米 Key</el-checkbox>
            <el-checkbox v-if="aiDetectionConfigured?.has_feishu_webhook" v-model="aiDetectionForm.clear_feishu_webhook">清除已保存的 Webhook</el-checkbox>
          </div>
        </el-form>
        <el-alert
          title="每台设备保留最近三个任务的检测日志及对应图片。现场帧和可信匹配的任务缩略图会随日志保存；超出保留范围或存储上限时自动清理旧任务图片。"
          type="info"
          show-icon
          :closable="false"
        />
      </div>
      <template #footer>
        <el-button @click="aiDetectionDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="aiDetectionSaving" @click="saveAiDetectionSettings">保存配置</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="aiDetectionLogsDialogVisible"
      width="min(860px, calc(100vw - 24px))"
      align-center
      class="ai-detection-logs-dialog"
      append-to-body
    >
      <template #header>
        <div class="drawer-title">
          <strong>{{ aiDetectionLogsPrinter?.name || '打印机' }} · AI 检测日志</strong>
          <span>{{ aiDetectionLogsPrinter ? displaySerial(aiDetectionLogsPrinter.serial) : '' }}</span>
        </div>
      </template>
      <div v-loading="aiDetectionLogsLoading" class="ai-detection-logs-shell">
        <el-alert v-if="!aiDetectionLogsLoading && !aiDetectionLogs.length" title="暂无 AI 检测记录" description="设备开始检测后，正常结果、异常结果和取帧失败都会记录在这里。" type="info" :closable="false" />
        <div v-else class="ai-detection-log-list">
          <article v-for="log in aiDetectionLogs" :key="log.id" class="ai-detection-log-card" :class="`is-${log.status || 'unknown'}`">
            <div class="ai-detection-log-head">
              <div><strong>{{ aiDetectionStatusLabel(log.status) }}</strong><span>{{ aiLogTime(log.checked_at || log.created_at) }}</span></div>
              <div><el-tag size="small" :type="aiDetectionStatusType(log.status)">{{ Math.round(Number(log.confidence || 0) * 100) }}%</el-tag><el-tag size="small" type="info">{{ log.frame_source || 'unknown' }}</el-tag></div>
            </div>
            <div class="ai-detection-log-meta">
              <span>任务：{{ log.job || '当前任务' }}</span><span>尝试：{{ log.attempts || 0 }} 次</span><span v-if="log.alerted">已发送飞书</span>
              <span v-if="log.frame_captured_at">取帧：{{ aiLogTime(log.frame_captured_at) }}</span>
            </div>
            <div class="ai-detection-log-images">
              <figure class="ai-detection-log-image">
                <figcaption>本次请求现场帧 <small>{{ log.frame_source || '来源未知' }}</small></figcaption>
                <el-image
                  v-if="log.frame_image_url"
                  :src="log.frame_image_url"
                  :preview-src-list="[log.frame_image_url]"
                  fit="contain"
                  loading="lazy"
                  preview-teleported
                  hide-on-click-modal
                />
                <div v-else class="ai-detection-image-empty">{{ log.frame_image_available === false ? '本次现场帧未能保存' : '此记录没有现场帧图片' }}</div>
              </figure>
              <figure v-if="log.reference_image_url || log.reference_image_skipped_reason" class="ai-detection-log-image">
                <figcaption>任务模型参考图 <small>{{ log.reference_image_source || '未附加' }}</small></figcaption>
                <el-image
                  v-if="log.reference_image_url"
                  :src="log.reference_image_url"
                  :preview-src-list="[log.reference_image_url]"
                  fit="contain"
                  loading="lazy"
                  preview-teleported
                  hide-on-click-modal
                />
                <div v-else class="ai-detection-image-empty">{{ log.reference_image_skipped_reason || '没有可靠匹配的任务缩略图' }}</div>
              </figure>
            </div>
            <p><strong>画面描述：</strong>{{ log.description || '无' }}</p>
            <p><strong>判定理由：</strong>{{ log.reason || '无' }}</p>
            <p v-if="log.error" class="ai-detection-log-error"><strong>错误：</strong>{{ log.error }}</p>
            <details v-if="log.raw"><summary>查看模型原始输出</summary><pre>{{ log.raw }}</pre></details>
          </article>
        </div>
      </div>
      <template #footer><el-button @click="aiDetectionLogsDialogVisible = false">关闭</el-button></template>
    </el-dialog>

    <el-dialog v-model="createDialogVisible" title="新建模型" width="520px">
      <el-form label-position="top">
        <el-form-item label="模型名称" required>
          <el-input v-model="createForm.name" placeholder="例如 P1S 风道支架" @keyup.enter="createModel" />
        </el-form-item>
        <el-form-item label="分组">
          <el-select
            v-model="createForm.group_name"
            class="form-control-wide"
            filterable
            allow-create
            clearable
            default-first-option
            placeholder="可选，例如 工装 / 客户件 / 测试件"
          >
            <el-option v-for="group in groups" :key="`create-${group.name}`" :label="`${group.name} (${group.count})`" :value="group.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="标签">
          <el-select
            v-model="createForm.tags"
            class="form-control-wide"
            multiple
            filterable
            allow-create
            clearable
            collapse-tags
            collapse-tags-tooltip
            default-first-option
            placeholder="可选，选择或输入新标签"
          >
            <el-option v-for="tag in tags" :key="`create-tag-${tag.name}`" :label="`${tag.name} (${tag.count})`" :value="tag.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="所属合集">
          <el-select v-model="createForm.collection_id" class="form-control-wide" clearable placeholder="不加入合集">
            <el-option v-for="collection in modelCollections" :key="`create-collection-${collection.id}`" :label="`${collection.name} (${collection.model_count || 0})`" :value="collection.id" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingModel" @click="createModel">创建</el-button>
      </template>
    </el-dialog>


<el-dialog v-model="collectionDialogVisible" :title="editingCollection ? '编辑模型合集' : '新建模型合集'" width="520px" align-center>
      <el-form label-position="top" class="collection-form">
        <el-form-item label="合集名称" required>
          <el-input v-model="collectionForm.name" maxlength="80" show-word-limit placeholder="例如：家居改造 / 工作室项目" @keyup.enter="saveCollection" />
        </el-form-item>
        <el-form-item label="说明">
          <el-input v-model="collectionForm.description" type="textarea" :rows="3" maxlength="240" show-word-limit placeholder="可选，用于说明合集用途" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="collectionDialogVisible = false">取消</el-button>
        <el-button class="collection-confirm-button" type="primary" :loading="collectionSaving" @click="saveCollection">保存合集</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="moveToCollectionDialogVisible"
      width="560px"
      align-center
      class="move-collection-dialog"
      :close-on-click-modal="!movingModelToCollection"
      :close-on-press-escape="!movingModelToCollection"
      @close="closeMoveToCollectionDialog"
    >
      <template #header>
        <div class="move-collection-title">
          <span><el-icon><FolderOpened /></el-icon></span>
          <div>
            <strong>移动到合集</strong>
            <small>{{ moveToCollectionModel?.name || '选择模型合集' }}</small>
          </div>
        </div>
      </template>
      <div class="move-collection-content">
        <div v-if="!modelCollections.length" class="move-collection-empty">
          <el-icon><Collection /></el-icon>
          <span>还没有模型合集，请先创建合集后再移动模型。</span>
        </div>
        <el-radio-group v-else v-model="moveToCollectionId" class="move-collection-options">
          <el-radio
            v-for="collection in modelCollections"
            :key="`move-collection-${collection.id}`"
            :value="collection.id"
            border
            :disabled="Number(moveToCollectionModel?.collection_id) === Number(collection.id)"
          >
            <span class="move-collection-option-copy">
              <strong>{{ collection.name }}</strong>
              <small>{{ Number(collection.model_count || 0) }} 个模型{{ Number(moveToCollectionModel?.collection_id) === Number(collection.id) ? ' · 当前所在合集' : '' }}</small>
            </span>
          </el-radio>
        </el-radio-group>
      </div>
      <template #footer>
        <el-button round @click="closeMoveToCollectionDialog">取消</el-button>
        <el-button
          round
          type="primary"
          :icon="FolderOpened"
          :disabled="!moveToCollectionId || Number(moveToCollectionModel?.collection_id) === Number(moveToCollectionId)"
          :loading="movingModelToCollection"
          @click="confirmMoveModelToCollection"
        >确认移动</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="deleteCollectionDialogVisible" title="删除模型合集" width="560px" align-center class="delete-collection-dialog">
      <div v-if="editingCollection" class="delete-collection-content">
        <div class="delete-collection-warning">
          <el-icon><WarnTriangleFilled /></el-icon>
          <div><strong>合集「{{ editingCollection.name }}」包含 {{ Number(editingCollection.model_count || 0) }} 个模型</strong><span>请选择删除合集后的数据处理方式。</span></div>
        </div>
        <el-radio-group v-model="deleteCollectionMode" class="collection-delete-options">
          <el-radio value="keep" border>
            <strong>仅删除合集</strong>
            <small>保留其中所有模型，并将它们释放到“全部模型”。</small>
          </el-radio>
          <el-radio value="cascade" border class="danger-option">
            <strong>级联删除合集及模型</strong>
            <small>同时删除合集内模型、版本记录和对应文件，此操作不可撤销。</small>
          </el-radio>
        </el-radio-group>
      </div>
      <template #footer>
        <el-button @click="deleteCollectionDialogVisible = false">取消</el-button>
        <el-button :type="deleteCollectionMode === 'cascade' ? 'danger' : 'primary'" :loading="deletingCollection" @click="confirmDeleteCollection">确认{{ deleteCollectionMode === 'cascade' ? '级联删除' : '删除合集' }}</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="modelImportPreviewDialogVisible"
      width="860px"
      align-center
      class="model-import-preview-dialog"
      :close-on-click-modal="!importingModels"
      :close-on-press-escape="!importingModels"
      @close="closeModelImportPreview"
    >
      <template #header>
        <div class="import-preview-title">
          <strong>导入模型包预览</strong>
          <span>{{ modelImportFile?.name || '等待选择 zip 包' }}</span>
        </div>
      </template>
      <div v-loading="modelImportPreviewLoading" class="import-preview-shell">
        <section class="import-preview-summary">
          <div>
            <small>模型</small>
            <strong>{{ modelImportPreview?.summary?.model_count || 0 }}</strong>
          </div>
          <div>
            <small>版本</small>
            <strong>{{ modelImportPreview?.summary?.version_count || 0 }}</strong>
          </div>
          <div class="ok">
            <small>可导入版本</small>
            <strong>{{ modelImportPreview?.summary?.importable_version_count || 0 }}</strong>
          </div>
          <div class="muted">
            <small>重复版本</small>
            <strong>{{ modelImportPreview?.summary?.duplicate_version_count || 0 }}</strong>
          </div>
        </section>
        <el-scrollbar max-height="520px" class="import-preview-scroll">
          <div class="import-preview-list">
            <article v-for="item in modelImportPreview?.models || []" :key="`${item.name}-${item.group_name}`" class="import-preview-card">
              <div class="import-preview-thumb">
                <img v-if="item.thumbnail_data_url" :src="item.thumbnail_data_url" :alt="`${item.name || '导入模型'} 缩略图`">
                <span v-else>3MF</span>
              </div>
              <div class="import-preview-info">
                <div class="import-preview-card-head">
                  <div>
                    <strong>{{ item.name || '导入模型' }}</strong>
                    <small>{{ item.group_name || '未分组' }} · {{ item.version_count || 0 }} 个版本</small>
                  </div>
                  <el-tag :type="importPreviewStatusType(item)" effect="light">{{ item.status_label || '待导入' }}</el-tag>
                </div>
                <div class="import-preview-pills">
                  <span>可导入 {{ item.importable_version_count || 0 }}</span>
                  <span>重复 {{ item.duplicate_version_count || 0 }}</span>
                  <span v-if="item.existing_model_id">合并到已有模型 #{{ item.existing_model_id }}</span>
                  <span v-if="item.warning_count">提示 {{ item.warning_count }}</span>
                </div>
                <div class="import-preview-tags">
                  <el-tag v-for="tag in item.tags || []" :key="`${item.name}-${tag}`" size="small" effect="plain">{{ tag }}</el-tag>
                </div>
              </div>
              <div class="import-preview-versions">
                <div
                  v-for="version in item.versions || []"
                  :key="`${version.asset_path}-${version.file_sha1}`"
                  class="import-preview-version"
                  :class="{ duplicate: version.duplicate, warning: version.warning }"
                >
                  <span>v{{ version.version_no || '?' }} · {{ version.display_name || version.original_filename || '版本文件' }}</span>
                  <el-tag v-if="version.importable" size="small" type="success" effect="light">可导入</el-tag>
                  <el-tag v-else-if="version.duplicate" size="small" type="info" effect="plain">{{ version.duplicate_reason || '重复' }}</el-tag>
                  <el-tag v-else-if="version.warning" size="small" type="warning" effect="light">{{ version.warning }}</el-tag>
                </div>
              </div>
            </article>
            <el-empty v-if="!modelImportPreviewLoading && !(modelImportPreview?.models || []).length" description="没有读取到模型清单" />
          </div>
        </el-scrollbar>
      </div>
      <template #footer>
        <el-button :disabled="importingModels" @click="closeModelImportPreview">取消</el-button>
        <el-button type="primary" :loading="importingModels" :disabled="!modelImportableVersionCount()" @click="confirmModelImport">
          确认导入 {{ modelImportableVersionCount() || '' }}
        </el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="detailDrawerVisible" size="720px" destroy-on-close class="model-detail-drawer">
      <template #header>
        <div class="drawer-title">
          <strong>{{ activeModel?.name || '模型详情' }}</strong>
          <span>{{ activeModel?.version_count || 0 }} 个版本 · 成功 {{ activeModel?.total_success_count || 0 }} 次</span>
        </div>
      </template>

      <div v-loading="loadingDetail" class="model-detail-plus">
        <div class="model-detail-stats">
          <div>
            <small>版本</small>
            <strong>{{ activeModelStats.versions }}</strong>
          </div>
          <div>
            <small>打印批次</small>
            <strong>{{ activeModelStats.batches }}</strong>
          </div>
          <div>
            <small>成功</small>
            <strong>{{ activeModelStats.success }}</strong>
          </div>
          <div class="failed">
            <small>失败</small>
            <strong>{{ activeModelStats.failed }}</strong>
          </div>
        </div>
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <strong>基础信息</strong>
              <el-button type="danger" plain :icon="Delete" @click="deleteActiveModel">删除模型</el-button>
            </div>
          </template>
          <el-form label-position="top" class="detail-form">
            <el-form-item label="模型名称" required>
              <el-input v-model="editForm.name" />
            </el-form-item>
            <el-form-item label="分组">
              <el-select
                v-model="editForm.group_name"
                class="form-control-wide"
                filterable
                allow-create
                clearable
                default-first-option
                placeholder="可选"
              >
                <el-option v-for="group in groups" :key="`edit-${group.name}`" :label="`${group.name} (${group.count})`" :value="group.name" />
              </el-select>
            </el-form-item>
            <el-form-item label="标签">
              <el-select
                v-model="editForm.tags"
                class="form-control-wide"
                multiple
                filterable
                allow-create
                clearable
                collapse-tags
                collapse-tags-tooltip
                default-first-option
                placeholder="可选，选择或输入新标签"
              >
                <el-option v-for="tag in tags" :key="`edit-tag-${tag.name}`" :label="`${tag.name} (${tag.count})`" :value="tag.name" />
              </el-select>
            </el-form-item>
            <el-form-item label="所属合集">
              <el-select v-model="editForm.collection_id" class="form-control-wide" clearable placeholder="不加入合集">
                <el-option v-for="collection in modelCollections" :key="`edit-collection-${collection.id}`" :label="`${collection.name} (${collection.model_count || 0})`" :value="collection.id" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :icon="Edit" :loading="savingModel" @click="saveActiveModel">保存信息</el-button>
            </el-form-item>
          </el-form>
        </el-card>

        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <strong>版本文件</strong>
              <el-button type="primary" :icon="Upload" @click="openUploadDialog">上传版本</el-button>
            </div>
          </template>
          <div v-if="activeModel?.versions?.length" class="version-list-plus">
            <article v-for="version in activeModel.versions" :key="version.id" class="version-row-plus">
              <button
                class="version-thumb-button"
                type="button"
                @click="showPlates(version)"
              >
                <el-image class="version-thumb" :src="modelThumbnail(version)" fit="contain" />
              </button>
              <div class="version-main">
                <div class="version-title-line">
                  <strong>v{{ version.version_no }} · {{ versionTitle(version) }}</strong>
                  <el-tag v-if="version.display_name" size="small" effect="plain">别名</el-tag>
                </div>
                <small v-if="version.display_name" class="version-origin-name" :title="version.original_filename">原文件：{{ version.original_filename }}</small>
                <small>{{ versionTarget(plateVersionData(version)) }}</small>
                <small>{{ plateSummary(version) }} · {{ fileSizeLabel(version.file_size) }}</small>
                <div class="version-note-panel" @click.stop>
                  <template v-if="editingVersionInfo[Number(version.id)]">
                    <el-input
                      v-model="versionInfoDrafts[Number(version.id)].display_name"
                      maxlength="120"
                      show-word-limit
                      placeholder="版本名称或别名，可留空"
                    />
                    <el-input
                      v-model="versionInfoDrafts[Number(version.id)].notes"
                      type="textarea"
                      :rows="2"
                      maxlength="1000"
                      show-word-limit
                      placeholder="版本备注，例如适用场景、调参说明、切片备注"
                    />
                    <div class="version-note-actions">
                      <el-button size="small" @click="cancelEditVersionInfo(version)">取消</el-button>
                      <el-button size="small" type="primary" :loading="savingVersionInfo[Number(version.id)]" @click="saveVersionInfo(version)">保存</el-button>
                    </div>
                  </template>
                  <template v-else>
                    <div class="version-note-readonly">
                      <span>{{ version.notes || '暂无版本备注' }}</span>
                      <el-button size="small" plain :icon="Edit" @click="beginEditVersionInfo(version)">编辑备注</el-button>
                    </div>
                  </template>
                </div>
                <span v-for="pill in printTimePills(plateVersionData(version))" :key="`${version.id}-time-${pill.key}`" class="meta-pill meta-pill-time" :title="pill.label">{{ pill.label }}</span>
                <span class="meta-pill meta-pill-usage" :title="filamentUsageTitle(plateVersionData(version)) || filamentUsageDisplay(plateVersionData(version))">{{ filamentUsageDisplay(plateVersionData(version)) }}</span>
                <div class="filament-row">
                  <el-tooltip
                    v-for="filament in plateVersionData(version).filaments || []"
                    :key="`${version.id}-${filament.index}-${filament.type}`"
                    placement="top"
                    :content="[filament.type, filament.name, filament.preset, filament.brand].filter(Boolean).join(' · ')"
                  >
                    <el-tag size="small" effect="plain">
                      {{ filament.type || '未知耗材' }}{{ filament.name ? ` · ${filament.name}` : '' }}
                    </el-tag>
                  </el-tooltip>
                </div>
                <div class="version-history-plus" v-if="version.history?.job_count">
                  <div class="history-summary">
                    <el-tag size="small" effect="light">批次 {{ version.history.job_count || 0 }}</el-tag>
                    <el-tag size="small" type="success" effect="light">成功 {{ version.history.success_count || 0 }}</el-tag>
                    <el-tag size="small" type="danger" effect="light">失败 {{ version.history.failed_count || 0 }}</el-tag>
                  </div>
                  <article v-for="job in recentVersionJobs(version)" :key="job.id" class="history-job-row">
                    <el-tag size="small" :type="jobStatusType(job.status)" effect="plain">{{ job.status === 'cancelled' ? '已停止' : job.status === 'interrupted' ? '已中断' : job.status || 'created' }}</el-tag>
                    <span>{{ job.created_at || '-' }}</span>
                    <small :title="jobPrinterSummary(job)">{{ jobPrinterSummary(job) }}</small>
                  </article>
                </div>
              </div>
              <div class="version-actions">
                <el-tag type="success" effect="light">成功 {{ version.history?.success_count || 0 }}</el-tag>
                <el-button
                   :title="currentPlate(version)?.reason" :disabled="!currentPlate(version)?.printable" class="version-print-button"
                  type="primary"
                  plain
                  :icon="Collection"
                  @click.stop="prepareBatchPrint(version)"
                >
                  打印当前盘
                </el-button>
                <el-button link type="primary" @click.stop="showPlates(version)">分盘预览</el-button>
                <el-button type="danger" link :icon="Delete" @click.stop="deleteVersion(version)">删除版本</el-button>
              </div>
            </article>
          </div>
          <el-empty v-else description="还没有版本，先上传一个 3MF 文件" />
        </el-card>
      </div>
    </el-drawer>

    <el-dialog v-model="uploadDialogVisible" title="上传版本文件" width="520px">
      <el-upload
        v-model:file-list="uploadFiles"
        drag
        :auto-upload="false"
        :limit="1"
        :accept="MODEL_UPLOAD_ACCEPT"
      >
        <el-icon class="el-icon--upload"><Upload /></el-icon>
        <div class="el-upload__text">拖入 .3mf / .gcode.3mf，或点击选择</div>
        <template #tip>
          <div class="el-upload__tip">每次上传都会保存为当前模型的新版本。</div>
        </template>
      </el-upload>
      <template #footer>
        <el-button @click="uploadDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="uploadingVersion" @click="uploadVersion">上传版本</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="temperatureDialogVisible" width="620px" align-center class="temperature-dialog">
      <template #header>
        <div class="temperature-dialog-head">
          <span class="temperature-head-icon"><HotWater /></span>
          <div>
            <strong>温度控制</strong>
            <small>{{ activePrinter?.name || '未选择打印机' }}</small>
          </div>
        </div>
      </template>
      <div class="temperature-dialog-body">
        <div class="temperature-status-strip">
          <span>喷嘴 {{ activePrinter?.temperature?.nozzle ?? '-' }}/{{ activePrinter?.temperature?.nozzle_target ?? '-' }}°C</span>
          <span>热床 {{ activePrinter?.temperature?.bed ?? '-' }}/{{ activePrinter?.temperature?.bed_target ?? '-' }}°C</span>
        </div>
        <el-form label-position="top" class="temperature-form-plus">
          <el-form-item class="temperature-zone-card nozzle" label="喷嘴目标温度">
            <template #label>
              <span class="temperature-zone-label">喷嘴目标温度 <em>°C</em></span>
            </template>
            <el-input v-model="temperatureForm.nozzle_temp" type="number" min="0" max="285" placeholder="0-285" />
          </el-form-item>
          <el-form-item class="temperature-zone-card bed" label="热床目标温度">
            <template #label>
              <span class="temperature-zone-label">热床目标温度 <em>°C</em></span>
            </template>
            <el-input v-model="temperatureForm.bed_temp" type="number" min="0" max="90" placeholder="0-90" />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="setRoomTemperature">常温</el-button>
        <el-button @click="temperatureDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="activePrinter ? isActionLoading(activePrinter, 'temperature') : false" @click="submitTemperature">保存温度</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="hmsMappingDialogVisible" width="560px" align-center class="hms-mapping-dialog color-mapping-dialog">
      <template #header>
        <div class="color-mapping-head">
          <strong>维护 HMS 中文说明</strong>
          <small>保存后同一 HMS 错误码会优先展示本地说明</small>
        </div>
      </template>
      <div class="hms-mapping-card">
        <label class="hms-mapping-field code-field">
          <span>HMS 错误代码</span>
          <el-input v-model="hmsMappingForm.hms_code" disabled />
        </label>
        <label class="hms-mapping-field">
          <span>中文标题</span>
          <el-input v-model="hmsMappingForm.title" placeholder="例如 AMS 耗材用尽 / 热床温度异常" maxlength="80" clearable />
        </label>
        <label class="hms-mapping-field wide">
          <span>中文注释</span>
          <el-input v-model="hmsMappingForm.description" type="textarea" :rows="3" placeholder="填写更完整的错误含义，留空也可以" maxlength="240" show-word-limit />
        </label>
        <label class="hms-mapping-field wide">
          <span>处理建议</span>
          <el-input v-model="hmsMappingForm.suggestion" type="textarea" :rows="2" placeholder="例如 检查耗材、重新装载后继续打印" maxlength="240" show-word-limit />
        </label>
      </div>
      <template #footer>
        <el-button @click="hmsMappingDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="hmsMappingSaving" @click="saveHmsMapping">保存说明</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="colorMappingDialogVisible" width="520px" align-center class="color-mapping-dialog">
      <template #header>
        <div class="color-mapping-head">
          <strong>耗材颜色映射</strong>
          <small>保存后同色 RGB 优先展示中文注释</small>
        </div>
      </template>
      <div class="color-mapping-card">
        <div class="color-mapping-column source">
          <span>RGB 编码</span>
          <strong>{{ colorMappingForm.rgb_code || '-' }}</strong>
        </div>
        <div class="color-mapping-arrow">→</div>
        <label class="color-mapping-column target">
          <span>中文注释</span>
          <el-input v-model="colorMappingForm.label" placeholder="例如 白色 / 透明白 / 自定义颜色" maxlength="32" clearable />
        </label>
      </div>
      <template #footer>
        <el-button @click="colorMappingDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="colorMappingSaving" @click="saveColorMapping">保存映射</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="videoDialogVisible" width="780px" align-center class="media-dialog" @closed="closeVideoDialog">
      <template #header>
        <div class="video-dialog-title">
          <div class="drawer-title">
            <strong>{{ activePrinter?.name || '实时画面' }}</strong>
            <span>
              <button
                v-if="activePrinter?.serial"
                class="serial-mask-button"
                type="button"
                :title="serialToggleTitle(activePrinter.serial)"
                @click.stop="toggleSerialReveal(activePrinter.serial)"
              >
                {{ displaySerial(activePrinter.serial) }}
              </button>
            </span>
          </div>
          <label class="camera-interpolation-control" title="在相邻真实帧之间生成平滑过渡帧">
            <span>插帧</span>
            <el-switch
              :model-value="frameInterpolationEnabled"
              inline-prompt
              active-text="开"
              inactive-text="关"
              @change="(value: string | number | boolean) => setFrameInterpolationEnabled(Boolean(value))"
            />
          </label>
        </div>
      </template>
      <div class="media-dialog-body">
        <InterpolatedMjpeg
          v-if="activePrinter"
          :src="printerLiveStreamUrl(activePrinter)"
          :enabled="frameInterpolationEnabled"
          :active="videoDialogVisible"
        />
      </div>
    </el-dialog>

    <el-dialog v-model="axisDialogVisible" width="1040px" align-center destroy-on-close class="axis-control-dialog" @closed="closeAxisDialog">
      <template #header>
        <div class="axis-dialog-head">
          <div class="axis-dialog-identity">
            <span class="axis-dialog-mark"><el-icon><Aim /></el-icon></span>
            <div>
              <strong>{{ axisPrinter?.name || 'XYZ 运动控制' }}</strong>
              <span v-if="axisPrinter?.serial">
                <button class="serial-mask-button" type="button" :title="serialToggleTitle(axisPrinter.serial)" @click.stop="toggleSerialReveal(axisPrinter.serial)">
                  {{ displaySerial(axisPrinter.serial) }}
                </button>
                · P1S 运动控制
              </span>
            </div>
          </div>
          <div class="axis-dialog-head-actions">
            <span class="axis-transport-pill">{{ axisPrinter?.local_mqtt_enabled ? '本地 MQTT' : '云 MQTT' }}</span>
            <label class="camera-interpolation-control" title="在相邻真实帧之间生成平滑过渡帧">
              <span>插帧</span>
              <el-switch
                :model-value="frameInterpolationEnabled"
                inline-prompt
                active-text="开"
                inactive-text="关"
                @change="(value: string | number | boolean) => setFrameInterpolationEnabled(Boolean(value))"
              />
            </label>
          </div>
        </div>
      </template>

      <div class="axis-control-shell">
        <section class="axis-live-view">
          <InterpolatedMjpeg
            v-if="axisPrinter && printerLiveVideoAvailable(axisPrinter)"
            :src="printerLiveStreamUrl(axisPrinter)"
            :enabled="frameInterpolationEnabled"
            :active="axisDialogVisible"
          />
          <div v-else class="axis-live-unavailable">
            <el-icon><VideoCamera /></el-icon>
            <strong>当前摄像头暂不可用</strong>
            <span>轴控制仍可通过当前 MQTT 连接执行</span>
          </div>
          <span class="axis-live-badge"><i></i>实时画面</span>
        </section>

        <section class="axis-console" :class="{ 'is-busy': Boolean(axisCommandLoading) }">
          <div class="axis-console-heading">
            <div><span>运动控制台</span><strong>工具头与热床</strong></div>
            <span class="axis-safety-pill">仅空闲状态可用</span>
          </div>

          <div class="axis-console-grid">
            <div class="axis-xy-panel">
              <div class="axis-panel-title"><strong>X / Y</strong><span>工具头平移</span></div>
              <div class="axis-direction-pad">
                <div class="axis-step-cluster axis-step-up">
                  <button type="button" title="Y 轴正向移动 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Y', 10)"><el-icon><ArrowUp /></el-icon><span>10</span></button>
                  <button type="button" title="Y 轴正向移动 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Y', 1)"><el-icon><ArrowUp /></el-icon><span>1</span></button>
                </div>
                <div class="axis-step-cluster axis-step-left">
                  <button type="button" title="X 轴负向移动 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('X', -10)"><el-icon><ArrowLeft /></el-icon><span>10</span></button>
                  <button type="button" title="X 轴负向移动 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('X', -1)"><el-icon><ArrowLeft /></el-icon><span>1</span></button>
                </div>
                <button class="axis-home-button" type="button" title="一键归位 X/Y/Z" :disabled="Boolean(axisCommandLoading)" @click="homePrinterAxes">
                  <el-icon :class="{ 'is-loading': axisCommandLoading === 'HOME' }"><Aim /></el-icon><span>归位</span>
                </button>
                <div class="axis-step-cluster axis-step-right">
                  <button type="button" title="X 轴正向移动 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('X', 1)"><span>1</span><el-icon><ArrowRight /></el-icon></button>
                  <button type="button" title="X 轴正向移动 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('X', 10)"><span>10</span><el-icon><ArrowRight /></el-icon></button>
                </div>
                <div class="axis-step-cluster axis-step-down">
                  <button type="button" title="Y 轴负向移动 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Y', -1)"><el-icon><ArrowDown /></el-icon><span>1</span></button>
                  <button type="button" title="Y 轴负向移动 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Y', -10)"><el-icon><ArrowDown /></el-icon><span>10</span></button>
                </div>
              </div>
            </div>

            <div class="axis-z-panel">
              <div class="axis-panel-title"><strong>Z</strong><span>热床升降</span></div>
              <div class="axis-z-stack">
                <button type="button" title="热床上升 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Z', -10, 10)"><el-icon><ArrowUp /></el-icon><span>+10 mm</span></button>
                <button type="button" title="热床上升 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Z', -1, 1)"><el-icon><ArrowUp /></el-icon><span>+1 mm</span></button>
                <button type="button" title="热床下降 1mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Z', 1, -1)"><el-icon><ArrowDown /></el-icon><span>-1 mm</span></button>
                <button type="button" title="热床下降 10mm" :disabled="Boolean(axisCommandLoading)" @click="runAxisCommand('Z', 10, -10)"><el-icon><ArrowDown /></el-icon><span>-10 mm</span></button>
              </div>
            </div>
          </div>
          <p class="axis-console-note">每次点击只执行一个固定步距；移动前请确认喷嘴、热床及打印机内部无障碍物。</p>
        </section>
      </div>
    </el-dialog>

    <el-dialog v-model="cloudPrintDialogVisible" width="760px" align-center class="cloud-print-dialog" :close-on-click-modal="!cloudPrintSubmitting">
      <template #header>
        <div class="drawer-title">
          <strong>云打印切片文件</strong>
          <span>{{ cloudPrintPrinter?.name || displaySerial(cloudPrintPrinter?.serial) }}</span>
        </div>
      </template>
      <div class="cloud-print-shell" v-loading="cloudPrintCapabilityLoading">
        <div
          class="cloud-print-runtime"
          :class="{ 'is-ready': cloudPrintCapability?.available, 'is-error': cloudPrintCapability && !cloudPrintCapability.available }"
        >
          <span>{{ cloudPrintCapability?.available ? '云打印运行环境已就绪' : cloudPrintCapability?.reason || '正在检测云打印运行环境' }}</span>
          <el-button text :icon="RefreshRight" :loading="cloudPrintCapabilityLoading" @click="loadCloudPrintCapability">重新检测</el-button>
        </div>

        <section class="cloud-print-section">
          <div class="cloud-print-section-title">
            <strong>1. 选择切片文件</strong>
            <span>仅支持包含 G-code 的 3MF</span>
          </div>
          <el-upload
            v-model:file-list="cloudPrintUploadFiles"
            drag
            :auto-upload="false"
            :limit="1"
            accept=".3mf"
            :on-change="cloudPrintFileChanged"
            :disabled="cloudPrintUploading || cloudPrintSubmitting"
          >
            <el-icon class="el-icon--upload"><Upload /></el-icon>
            <div class="el-upload__text">{{ cloudPrintUploading ? '正在解析切片文件' : '拖入文件，或点击选择 .gcode.3mf' }}</div>
          </el-upload>
        </section>

        <section v-if="cloudPrintDetails" class="cloud-print-section">
          <div class="cloud-print-section-title">
            <strong>2. 打印参数</strong>
            <span>{{ cloudPrintDetails.name }} · {{ cloudPrintDetails.plates?.length || 0 }} 个盘</span>
          </div>
          <div class="cloud-print-parameter-layout">
            <button
              v-if="cloudPrintSelectedPlate?.thumbnail_data_url"
              class="cloud-print-thumbnail"
              type="button"
              title="预览当前打印盘"
              @click="openPreview(cloudPrintProjectName || cloudPrintDetails.name || '切片预览', cloudPrintSelectedPlate.thumbnail_data_url, `盘 ${cloudPrintPlateIndex || '-'}`)"
            >
              <img :src="cloudPrintSelectedPlate.thumbnail_data_url" :alt="`${cloudPrintProjectName || '模型'}切片缩略图`">
              <span>盘 {{ cloudPrintPlateIndex }}</span>
            </button>
            <div v-else class="cloud-print-thumbnail is-empty" aria-label="切片文件没有内置缩略图">
              <el-icon><Collection /></el-icon>
              <span>无内置预览图</span>
            </div>
            <div class="cloud-print-form-grid">
            <label>
              <span>任务名称</span>
              <el-input v-model="cloudPrintProjectName" maxlength="80" />
            </label>
            <label>
              <span>打印盘</span>
              <el-select :model-value="cloudPrintPlateIndex" @change="selectCloudPrintPlate">
                <el-option
                  v-for="plate in cloudPrintDetails.plates || []"
                  :key="plate.index"
                  :label="`盘 ${plate.index} · ${bedTypeLabel(plate.bed_type)}`"
                  :value="plate.index"
                />
              </el-select>
            </label>
            <label>
              <span>打印板</span>
              <el-select v-model="cloudPrintBedType" allow-create filterable>
                <el-option label="纹理 PEI 板" value="textured_plate" />
                <el-option label="光面 PEI / 高温板" value="hot_plate" />
                <el-option label="冷板" value="cool_plate" />
                <el-option label="SuperTack 板" value="supertack_plate" />
              </el-select>
            </label>
            <div class="cloud-print-plate-meta">
              <span>喷嘴 {{ nozzleDiameterDisplay(cloudPrintSelectedPlate?.nozzle_diameter) }} mm</span>
              <span>耗材 {{ cloudPrintSelectedPlate?.filament_types?.join(' / ') || '未解析' }}</span>
              <span :class="{ 'is-warning': !(cloudPrintSelectedPlate?.printer_model?.known || cloudPrintDetails.printer_model?.known) }">
                目标机型 {{ cloudPrintSelectedPlate?.printer_model?.label || cloudPrintDetails.printer_model?.label || '未解析' }}
              </span>
            </div>
            </div>
          </div>
        </section>

        <section v-if="cloudPrintDetails" class="cloud-print-section">
          <div class="cloud-print-section-title">
            <strong>3. 耗材与打印选项</strong>
            <span>打印前会再次校验机器状态与材质</span>
          </div>
          <el-radio-group :model-value="cloudPrintUseAMS ? 'ams' : 'external'" class="cloud-print-source-toggle" @change="selectCloudPrintSource">
            <el-radio-button value="ams">AMS</el-radio-button>
            <el-radio-button value="external">外挂耗材</el-radio-button>
          </el-radio-group>
          <div v-if="cloudPrintUseAMS" class="cloud-print-mapping-list">
            <label v-for="(_, index) in Array.from({ length: cloudPrintFilamentCount })" :key="`cloud-mapping-${index}`">
              <span>耗材 {{ index + 1 }} · {{ cloudPrintSelectedPlate?.filament_types?.[index] || '未知材质' }}</span>
              <el-select v-model="cloudPrintMappings[index]" placeholder="选择 AMS 通道">
                <el-option
                  v-for="option in cloudPrintAMSOptions"
                  :key="option.raw_id"
                  :label="amsOptionLabel(option)"
                  :value="amsOptionValue(option)"
                />
              </el-select>
            </label>
          </div>
          <div v-else class="cloud-print-external-note" :class="{ 'is-warning': !cloudPrintExternalOption }">
            {{ cloudPrintExternalOption ? `已识别：${amsOptionLabel(cloudPrintExternalOption)}` : '未读取到外挂耗材信息，暂时不能使用外挂模式' }}
          </div>
          <div class="batch-print-options-row cloud-print-options-row">
            <el-checkbox v-model="cloudPrintOptions.bed_leveling">热床调平</el-checkbox>
            <el-checkbox v-model="cloudPrintOptions.flow_cali" :disabled="!printerSupportsAdvancedCalibration(cloudPrintPrinter)">流量校准</el-checkbox>
            <el-checkbox v-model="cloudPrintOptions.vibration_cali" :disabled="!printerSupportsAdvancedCalibration(cloudPrintPrinter)">振动校准</el-checkbox>
            <el-checkbox v-model="cloudPrintOptions.timelapse">延时摄影</el-checkbox>
          </div>
        </section>
      </div>
      <template #footer>
        <el-button :disabled="cloudPrintSubmitting" @click="cloudPrintDialogVisible = false">取消</el-button>
        <el-button
          type="primary"
          :loading="cloudPrintSubmitting"
          :disabled="!cloudPrintCanSubmit || cloudPrintUploading"
          @click="submitCloudPrintUpload"
        >
          确认云打印
        </el-button>
      </template>
    </el-dialog>
    <el-dialog v-model="plateDialog" class="plate-modal" width="min(1060px,94vw)" destroy-on-close append-to-body :title="'分盘预览 · '+(plateVersion?.original_filename||'')">
      <div class="plate-head"><el-radio-group v-model="plateMode"><el-radio-button value="盘面预览">盘面预览</el-radio-button><el-radio-button value="实时 3D" :disabled="!selectedPlate?.has_mesh">实时 3D</el-radio-button>
        <el-radio-button value="切片路径" :disabled="!selectedPlate?.plate_gcode">切片路径</el-radio-button>
      </el-radio-group><el-button @click="loadPlates(plateVersion,true)">重新解析</el-button></div>
      <div v-if="selectedPlate" class="plate-layout">
        <div class="plate-area" :class="{ 'path-area': plateMode==='切片路径' }">
          <ToolpathScene v-if="plateMode==='切片路径' && selectedPlate.plate_gcode && plateDialog"
            :key="plateVersion!.id+'-'+selectedPlate.index" :version="Number(plateVersion?.id)" :path="selectedPlate.plate_gcode" />
          <LibraryScene v-else-if="plateMode==='实时 3D' && plateDialog" :key="plateVersion!.id+'-'+selectedPlate.index" :single="plateList.length===1" :version-id="Number(plateVersion?.id)" :plate="selectedPlate.index" :model="selectedPlate.printer_model?.model"/>
          <el-image v-else-if="modelThumbnail(plateVersion)" fit="contain" :src="modelThumbnail(plateVersion)" :preview-src-list="[modelThumbnail(plateVersion)]" preview-teleported />
          <el-empty v-else description="该盘未提供缩略图"/>
        </div>
        <aside class="plate-data"><strong>第 {{selectedPlate.index}} 盘 {{selectedPlate.name}}</strong><el-tag :type="selectedPlate.printable?'success':'warning'">{{selectedPlate.printable?'可打印':selectedPlate.plate_gcode?'需检查':'未切片'}}</el-tag>
          <dl><template v-for="(value,key) in {'机型':selectedPlate.printer_model?.label,'喷嘴':selectedPlate.nozzle?.diameter?selectedPlate.nozzle.diameter+' mm':'','打印板':selectedPlate.bed_type,'耗材':selectedPlate.filaments?.map(f=>f.type).join(' / '),'层高':selectedPlate.parameters.layer_height,'墙层数':selectedPlate.parameters.wall_loops,'填充':selectedPlate.parameters.sparse_infill_density,'支撑':selectedPlate.parameters.enable_support==='0'?'关闭':selectedPlate.parameters.support_type,'预计时间':printTimeLabel(selectedPlate),'用量':filamentUsageLabel(selectedPlate)}" :key="key"><dt>{{key}}</dt><dd>{{value||'未知'}}</dd></template></dl>
          <small v-if="selectedPlate.reason">{{selectedPlate.reason}}</small>
          <div><el-button :disabled="!selectedPlate.has_mesh" :loading="slicerUploading" @click="sliceFromLibrary">去切片</el-button><el-button type="primary" :disabled="!selectedPlate.printable" @click="prepareBatchPrint(plateVersion!)">打印当前盘</el-button></div>
        </aside>
        <div class="plate-strip"><button v-for="p in plateList" :key="p.index" :class="{chosen:p.index===selectedPlate.index}" @click="choosePlate(plateVersion,p)"><img v-if="p.thumbnail" :src="'/api/model-versions/'+plateVersion?.id+'/thumbnail?plate='+p.index" loading="lazy"/><span>第 {{p.index}} 盘</span><small>{{p.printable?'可打印':p.plate_gcode?'需检查':'未切片'}}</small></button></div>
      </div><el-empty v-else :description="plateSummary(plateVersion)"/>
    </el-dialog>


    <el-dialog v-model="labelsVisible" title="设备标签 · NFC 与二维码" width="min(1000px, 96vw)" top="5vh" destroy-on-close>
      <PrinterLabels v-if="labelsVisible" :request="fetchJson" />
    </el-dialog>
    <el-drawer v-model="queueVisible" size="min(510px, 96vw)" title="后台下发队列" destroy-on-close>
      <DispatchQueue v-if="queueVisible" :focus="queueFocus" :load="loadQueue" :cancel="cancelQueued" />
    </el-drawer>

    <el-dialog v-model="batchDialogVisible" width="min(1180px, 96vw)" align-center class="batch-dialog" @close="handleBatchDialogClosed">
      <template #header>
        <div class="drawer-title">
          <strong>选择设备与耗材 · 第 {{ batchPlate }} 盘</strong>
          <span v-if="batchData?.version">{{ versionTitle(batchData.version) || '批量打印' }}</span>
        </div>
      </template>
      <div class="batch-shell">
        <aside class="batch-head">
          <div class="batch-transport-bar">
            <div class="batch-transport-toggle" role="group" aria-label="打印传输方式">
              <button type="button" :class="{ active: batchTransport === 'local' }" :disabled="batchLoading || batchSubmitting" @click="changeBatchTransport('local')">
                本地打印
              </button>
              <button type="button" :class="{ active: batchTransport === 'cloud' }" :disabled="batchLoading || batchSubmitting" @click="changeBatchTransport('cloud')">
                云打印
              </button>
            </div>
            <span>{{ batchTransport === 'cloud' ? '通过拓竹云上传并下发' : '通过局域网直接上传到打印机' }}</span>
          </div>
          <div>
            <strong>{{ batchData?.model?.name || '模型打印' }} · 第 {{ batchPlate }} 盘</strong>
            <p>{{ batchData?.version ? versionTarget(batchData.version) : '正在匹配可打印机器' }}</p>
            <div v-if="batchData?.version" class="batch-meta-pills">
              <span v-for="pill in printTimePills(batchData.version)" :key="`batch-time-${pill.key}`" class="meta-pill meta-pill-time" :title="pill.label">{{ pill.label }}</span>
              <span class="meta-pill meta-pill-usage" :title="filamentUsageTitle(batchData.version) || filamentUsageDisplay(batchData.version)">{{ filamentUsageDisplay(batchData.version) }}</span>
            </div>
            <div v-if="batchData?.version" class="batch-filament-panel">
              <span class="batch-filament-title">本次打印材质</span>
              <div v-if="batchData.version.filaments?.length" class="batch-filament-pills">
                <span
                  v-for="(filament, index) in batchData.version.filaments"
                  :key="`batch-filament-${index}-${filament.type || ''}`"
                  class="batch-filament-pill"
                  :title="filamentTooltip(filament)"
                >
                  <i :style="{ background: filament.color || '#f8fafc' }"></i>
                  <strong>{{ filamentDisplayLabel(filament, index) }}</strong>
                </span>
              </div>
              <span v-else class="batch-filament-empty">未解析到材质</span>
            </div>
            <div class="batch-print-options-panel">
              <span class="batch-filament-title">打印选项</span>
              <div class="batch-print-options-row">
                <el-checkbox v-model="batchPrintOptions.bed_leveling">热床调平</el-checkbox>
                <el-checkbox
                  v-model="batchPrintOptions.flow_cali"
                  :disabled="batchAdvancedCalibrationDisabled"
                  :title="advancedCalibrationDisabledTitle(batchAdvancedCalibrationDisabled)"
                >
                  流量校准
                </el-checkbox>
                <el-checkbox
                  v-model="batchPrintOptions.vibration_cali"
                  :disabled="batchAdvancedCalibrationDisabled"
                  :title="advancedCalibrationDisabledTitle(batchAdvancedCalibrationDisabled)"
                >
                  振动校准
                </el-checkbox>
                <el-checkbox v-model="batchPrintOptions.timelapse">延时摄影</el-checkbox>
              </div>
            </div>
          </div>
        </aside>
        <div class="batch-toolbar">
          <el-select v-model="batchGroup" clearable filterable placeholder="分组">
            <el-option v-for="group in batchPrinterGroups()" :key="group" :label="group" :value="group" />
          </el-select>
          <el-select v-model="batchStatus" placeholder="状态">
            <el-option label="全部" value="all" />
            <el-option label="可打印" value="eligible" />
            <el-option label="不可打印" value="ineligible" />
            <el-option label="打印中" value="running" />
            <el-option label="暂停" value="paused" />
            <el-option label="空闲" value="idle" />
            <el-option label="离线" value="offline" />
          </el-select>
          <el-input v-model="batchQuery" clearable :prefix-icon="Search" placeholder="搜索打印机名称 / 分组 / 串号" />
          <el-button plain :icon="RefreshRight" :loading="batchLoading" :disabled="batchSubmitting || !activeBatchVersionId" @click="refreshBatchPrinters">刷新设备</el-button>
        </div>
        <div class="batch-stat-strip">
          <el-tag effect="plain">全部 {{ batchStats.total }} 台</el-tag>
          <el-tag effect="plain">当前可见 {{ batchStats.visible }} 台</el-tag>
          <el-tag type="success" effect="light">可打印 {{ batchStats.visibleEligible }} 台</el-tag>
          <div class="batch-head-actions">
            <el-button plain size="small" :disabled="batchLoading || !batchStats.visibleEligible" @click="setVisibleBatchChecked(true)">全选可见</el-button>
            <el-button plain size="small" :disabled="batchLoading || !batchStats.selectedVisible" @click="setVisibleBatchChecked(false)">取消可见</el-button>
          </div>
        </div>
        <div class="batch-list-wrap" v-loading="batchLoading">
          <el-scrollbar class="batch-list-scroll">
            <el-empty v-if="!batchLoading && !filteredBatchPrinters.length" description="没有匹配的设备，请调整筛选条件" :image-size="64" />
            <div class="batch-printer-grid">
              <el-card
                v-for="item in filteredBatchPrinters"
                :key="batchPrinterKey(item)"
                class="batch-printer-card"
                :class="{ selected: batchChecked[batchPrinterKey(item)], disabled: !batchPrinterSelectable(item), 'pending-print': batchPendingPrintSerials[batchPrinterKey(item)] }"
                shadow="hover"
              >
                <label class="batch-printer-check">
                  <el-checkbox
                    :model-value="Boolean(batchChecked[batchPrinterKey(item)])"
                    :disabled="!batchPrinterSelectable(item)"
                    @change="setBatchChecked(item, Boolean($event))"
                  />
                  <span class="batch-printer-thumb">
                    <el-image v-if="item.snapshot_enabled && item.printer?.serial" :src="`/api/printers/${item.printer.serial}/snapshot`" fit="cover" lazy />
                    <span v-else>CAM</span>
                  </span>
                  <span class="batch-printer-meta">
                    <strong>{{ item.printer?.name || displaySerial(item.printer?.serial) }}</strong>
                    <span class="batch-printer-badges">
                      <el-tag size="small" :type="batchStatusType(item)" effect="light">{{ batchStatusLabel(item) }}</el-tag>
                      <el-tag v-if="!item.eligible && item.printer?.online" size="small" type="warning" effect="plain">条件不符</el-tag>
                    </span>
                    <small>
                      {{ item.printer?.machine_group || '未分组' }} · {{ item.printer?.model || '未知机型' }} ·
                      <button
                        v-if="item.printer?.serial"
                        class="serial-mask-button"
                        type="button"
                        :title="serialToggleTitle(item.printer.serial)"
                        @click.stop.prevent="toggleSerialReveal(item.printer.serial)"
                      >
                        {{ displaySerial(item.printer.serial) }}
                      </button>
                    </small>
                    <small>{{ item.printer?.host || '无 IP' }} · {{ item.printer?.print_status || item.job_status?.label || '待同步' }}</small>
                    <div v-if="item.warnings?.length" class="batch-bed-warning">
                      <el-icon><WarnTriangleFilled /></el-icon>
                      <span>{{ item.warnings.join('；') }}</span>
                    </div>
                  </span>
                </label>
                <div class="batch-printer-actions">
                  <template v-if="item.requirements?.filaments?.length && item.ams_options?.length">
                    <label v-for="(filament, index) in item.requirements.filaments" :key="`${batchPrinterKey(item)}-${index}`" class="batch-ams-select">
                      <span>耗材 {{ index + 1 }} {{ filament.type || '' }}</span>
                      <el-select
                        :model-value="batchMappingValue(batchPrinterKey(item), index)"
                        size="small"
                        placeholder="耗材通道"
                        @change="setBatchMapping(batchPrinterKey(item), index, String($event || ''))"
                      >
                        <el-option
                          v-for="option in item.ams_options || []"
                          :key="`${batchPrinterKey(item)}-${index}-${option.raw_id}`"
                          :label="amsOptionLabel(option)"
                          :value="amsOptionValue(option)"
                        >
                          <div class="ams-option-row">
                            <span class="ams-option-swatch" :style="{ background: displayColor(option.color) }"></span>
                            <span class="ams-option-text">
                              <strong>{{ option.label || option.raw_id || '未知通道' }}</strong>
                              <small>
                                <span v-if="amsOptionMaterialText(option)">{{ amsOptionMaterialText(option) }}</span>
                                <button
                                  v-if="option.color_text"
                                  :class="['color-code-button', 'compact', colorCodeButtonClass(option)]"
                                  type="button"
                                  :style="colorCodeButtonStyle(option)"
                                  title="编辑颜色中文映射"
                                  @click.stop.prevent="openColorMappingDialog(option)"
                                >
                                  {{ colorDisplayText(option) || option.color_text }}
                                </button>
                                <span v-if="!amsOptionMaterialText(option) && !option.color_text">未知耗材</span>
                              </small>
                            </span>
                          </div>
                        </el-option>
                      </el-select>
                    </label>
                  </template>
                  <em v-if="batchPendingPrintSerials[batchPrinterKey(item)]">已下发，等待刷新设备状态</em>
                  <em v-else-if="item.reasons?.length">{{ item.reasons.join('；') }}</em>
                </div>
              </el-card>
            </div>
          </el-scrollbar>
        </div>
        <div class="batch-selection-footer">
          <div>
            <strong>已选 {{ batchStats.selected }} 台</strong>
            <el-button v-if="batchData?.background_dispatch" link type="primary" @click="openQueue()">查看队列</el-button>
            <span v-if="batchStats.selected > batchStats.selectedVisible"> · 含筛选外 {{ batchStats.selected - batchStats.selectedVisible }} 台</span>
            <span v-else-if="batchStats.selected > 1"> · 下一步可设置错峰启动</span>
            <el-button v-if="batchRun.finished" link type="primary" @click="batchProgressDialogVisible = true">查看上次结果</el-button>
          </div>
          <el-button type="primary" :disabled="!batchStats.selected || batchLoading || batchProgressDialogVisible" @click="submitBatchPrint">下一步 · 核对下发</el-button>
        </div>
      </div>
    </el-dialog>

    <el-dialog v-model="batchProgressDialogVisible" width="min(660px, 96vw)" align-center class="batch-progress-dialog"
      :close-on-click-modal="!batchProgressRunning" :close-on-press-escape="!batchProgressRunning" :show-close="!batchProgressRunning"
      :before-close="handleBatchProgressDialogClose" @closed="handleBatchProgressClosed">
      <template #header>
        <div class="drawer-title">
          <strong>{{ batchReview ? '核对下发计划' : batchRun.finished ? '下发结果' : '下发进度' }}</strong>
          <span>{{ batchTransport === 'cloud' ? '云打印' : '本地打印' }} · 第 {{ batchPlate }} 盘 · {{ batchRun.steps.length }} 台</span>
        </div>
      </template>
      <div class="batch-progress-shell" v-loading="batchSubmitting && batchReview">
        <section class="batch-progress-head">
          <div>
            <strong>{{ batchProgressTitle }}</strong>
            <p :class="{ 'batch-caution': batchRun.finished && !batchRun.result }">{{ batchReview ? batchPrintOptionsLabel() : batchRun.summary }}</p>
          </div>
          <el-tag v-if="!batchReview && batchRun.steps.length > 1" effect="plain">{{ batchPlan.seconds ? `间隔 ${batchPlan.seconds} 秒` : '连续下发' }}</el-tag>
        </section>
        <section v-if="batchReview && batchRun.steps.length > 1" class="batch-pacing">
          <div class="batch-pacing-title">
            <strong>错峰启动</strong>
            <el-switch v-model="batchPaced" aria-label="错峰启动" @change="batchGrouped = false" />
          </div>
          <div v-if="batchPaced" class="batch-pacing-controls">
            <el-button v-for="n in paceChoices" :key="n" :type="batchSeconds === String(n) ? 'primary' : 'default'" @click="batchSeconds = String(n)">{{ n }} 秒</el-button>
            <el-input v-model="batchSeconds" inputmode="numeric" aria-label="自定义间隔秒数" placeholder="输入间隔"><template #prepend>自定义</template><template #append>秒</template></el-input>
          </div>
          <div v-if="batchData?.grouped_dispatch && batchPlan.canGroup" class="batch-group-ack">
            <el-checkbox v-model="batchGrouped">按组独立错峰 · 我已确认各组使用独立供电回路</el-checkbox>
            <small>不同组之间不等待，可能同时预热。共用回路时请保持全局错峰。</small>
          </div>
          <strong :class="{ 'batch-caution': batchPlan.error || !batchPaced }">{{ batchPlan.summary }}</strong>
          <small v-if="batchPaced">按下发顺序估算，不含上传和响应时间。间隔控制指令发送，不保证预热不重叠。</small>
        </section>
        <div v-if="batchReview && batchData?.background_dispatch" class="batch-queue-label batch-background">
          <el-switch v-model="batchBackground" active-text="后台排队" aria-label="后台排队" />
          <span>{{ batchBackground ? '按队列顺序执行，可关页面，请保持服务运行' : '前台执行，需保持页面打开' }}</span>
        </div>
        <div class="batch-queue-label">
          <strong>下发顺序</strong>
          <span v-if="batchProgressRunning">请保持页面打开</span>
          <span v-else-if="batchRun.finished">已下发不代表已开始打印</span>
          <span v-else>共 {{ batchRun.steps.length }} 台</span>
        </div>
        <section class="batch-progress-list">
          <article v-for="(step, index) in reviewSteps" :key="step.serial" class="batch-progress-step" :class="`is-${step.status}`">
            <span class="batch-progress-icon">
              <el-icon v-if="step.status === 'running'" class="batch-progress-spinner"><Loading /></el-icon>
              <el-icon v-else-if="step.status === 'success'"><CircleCheckFilled /></el-icon>
              <el-icon v-else-if="step.status === 'failed'"><CircleCloseFilled /></el-icon>
              <template v-else>{{ index + 1 }}</template>
            </span>
            <span class="batch-progress-copy">
              <strong>{{ step.printer_name || displaySerial(step.serial) }}<template v-if="step.machine_group"> · {{ step.machine_group }}</template></strong>
              <small v-if="step.status === 'failed'">{{ step.detail }}</small>
            </span>
            <span class="batch-progress-status">{{ batchReview ? batchPlan.labels[index] : step.status === 'failed' ? '失败' : step.detail }}</span>
          </article>
        </section>
      </div>
      <template #footer>
        <template v-if="batchReview">
          <el-button @click="closeBatchProgressDialog">返回选机</el-button>
          <el-button type="primary" :loading="batchSubmitting" :disabled="!!batchPlan.error" @click="startBatchProgressRun">{{ batchBackground ? '确认加入队列' : '确认前台下发' }} · {{ batchRun.steps.length }} 台</el-button>
        </template>
        <template v-else-if="batchProgressRunning">
          <span class="batch-stop-note">停止后，正在处理和已下发的设备不受影响</span>
          <el-button type="danger" plain :disabled="!batchRun.jobId || batchRun.started >= batchRun.steps.length || batchRun.stopping" @click="stopBatchPending">{{ batchRun.stopping ? '正在停止' : '停止后续下发' }}</el-button>
        </template>
        <el-button v-else type="primary" @click="closeBatchProgressDialog">返回设备列表</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="groupDialogVisible" title="修改打印机分组" width="420px">
      <el-form label-position="top">
        <el-form-item label="打印机">
          <el-input :model-value="activePrinter ? `${activePrinter.name || displaySerial(activePrinter.serial)} · ${displaySerial(activePrinter.serial)}` : ''" disabled />
        </el-form-item>
        <el-form-item label="分组">
          <el-select
            v-model="groupForm.machine_group"
            filterable
            allow-create
            default-first-option
            placeholder="未分组"
            @keydown.enter.capture.prevent="savePrinterGroupFromEnter"
          >
            <el-option label="未分组" value="未分组" />
            <el-option v-for="group in dashboardGroups" :key="group.name" :label="`${group.name} (${group.count})`" :value="group.name" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="groupDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="groupSaving" @click="savePrinterGroup">保存分组</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="storagePrintDialogVisible" width="620px" title="存储卡模型打印">
      <div class="storage-print-dialog">
        <div class="storage-print-title">
          <strong>{{ activeStorageFile?.name || activeStorageFile?.path || '模型文件' }}</strong>
          <small>
            {{ activeStoragePrinter?.name || displaySerial(activeStoragePrinter?.serial) }}
            <template v-if="activeStoragePrinter?.serial">
              ·
              <button
                class="serial-mask-button"
                type="button"
                :title="serialToggleTitle(activeStoragePrinter.serial)"
                @click.stop="toggleSerialReveal(activeStoragePrinter.serial)"
              >
                {{ displaySerial(activeStoragePrinter.serial) }}
              </button>
            </template>
          </small>
        </div>
        <div class="storage-print-summary-pills">
          <span class="storage-plate-pill" :title="activeStorageFile?.plate_gcode || '未解析到 plate gcode'">
            {{ plateNumberLabel(activeStorageFile?.plate_gcode) }}
          </span>
          <span v-for="pill in printTimePills(activeStorageFile || undefined)" :key="`storage-print-time-${pill.key}`" class="meta-pill meta-pill-time" :title="pill.label">{{ pill.label }}</span>
          <span class="meta-pill meta-pill-usage" :title="filamentUsageTitle(activeStorageFile || undefined) || filamentUsageDisplay(activeStorageFile || undefined)">
            {{ filamentUsageDisplay(activeStorageFile || undefined) }}
          </span>
        </div>
        <el-form label-position="top">
          <el-form-item label="发起方式">
            <el-select v-model="storagePrintForm.print_transport">
              <el-option label="自动" value="auto" />
              <el-option label="本地" value="local" />
              <el-option label="云端" value="cloud" />
              <el-option label="云 API" value="cloud-api" />
            </el-select>
          </el-form-item>
          <div class="print-option-row">
            <el-checkbox v-model="storagePrintForm.bed_leveling">热床调平</el-checkbox>
            <el-checkbox
              v-model="storagePrintForm.flow_cali"
              :disabled="storageAdvancedCalibrationDisabled()"
              :title="advancedCalibrationDisabledTitle(storageAdvancedCalibrationDisabled())"
            >
              流量校准
            </el-checkbox>
            <el-checkbox
              v-model="storagePrintForm.vibration_cali"
              :disabled="storageAdvancedCalibrationDisabled()"
              :title="advancedCalibrationDisabledTitle(storageAdvancedCalibrationDisabled())"
            >
              振动校准
            </el-checkbox>
            <el-checkbox v-model="storagePrintForm.timelapse">延时摄影</el-checkbox>
            <el-checkbox v-model="storagePrintForm.use_ams" :disabled="!activeStorageFile?.filaments?.length">指定耗材通道</el-checkbox>
          </div>
          <div v-if="storagePrintForm.use_ams && activeStorageFile?.filaments?.length" class="storage-print-ams">
            <label v-for="(filament, index) in activeStorageFile.filaments" :key="`storage-print-${index}`" class="batch-ams-select">
              <span>耗材 {{ index + 1 }} {{ filament.type || '' }}</span>
              <el-select :model-value="storagePrintMappings[index] || ''" size="small" placeholder="耗材通道" @change="storagePrintMappings[index] = String($event || '')">
                <el-option
                  v-for="option in storageFilamentOptions()"
                  :key="`storage-print-${index}-${option.raw_id}`"
                  :label="amsOptionLabel(option)"
                  :value="amsOptionValue(option)"
                >
                  <div class="ams-option-row">
                    <span class="ams-option-swatch" :style="{ background: displayColor(option.color) }"></span>
                    <span class="ams-option-text">
                      <strong>{{ option.label || option.raw_id || '未知通道' }}</strong>
                      <small>
                        <span v-if="amsOptionMaterialText(option)">{{ amsOptionMaterialText(option) }}</span>
                        <button
                          v-if="option.color_text"
                          :class="['color-code-button', 'compact', colorCodeButtonClass(option)]"
                          type="button"
                          :style="colorCodeButtonStyle(option)"
                          title="编辑颜色中文映射"
                          @click.stop.prevent="openColorMappingDialog(option)"
                        >
                          {{ colorDisplayText(option) || option.color_text }}
                        </button>
                        <span v-if="!amsOptionMaterialText(option) && !option.color_text">未知耗材</span>
                      </small>
                    </span>
                  </div>
                </el-option>
              </el-select>
            </label>
          </div>
        </el-form>
      </div>
      <div v-if="storageBedTypeWarning()" class="storage-bed-warning">
        <el-icon><WarnTriangleFilled /></el-icon>
        <span>{{ storageBedTypeWarning() }}</span>
      </div>
      <template #footer>
        <el-button @click="storagePrintDialogVisible = false">取消</el-button>
        <el-button
          type="primary"
          :loading="activeStoragePrinter ? isActionLoading(activeStoragePrinter, 'storage-print') : false"
          @click="submitStoragePrint"
        >
          发起打印
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="cloudCameraProbeVisible" width="640px" align-center class="cloud-camera-probe-dialog" @closed="stopCloudCameraStream">
      <template #header>
        <div class="cloud-camera-probe-title">
          <span><el-icon><VideoCamera /></el-icon></span>
          <div>
            <strong>云摄像头能力检测</strong>
            <small>{{ cloudCameraProbePrinterName() }}</small>
          </div>
        </div>
      </template>
      <div v-loading="cloudCameraProbeLoading" class="cloud-camera-probe-body">
        <el-alert
          :title="cloudCameraProbeTitle()"
          :type="cloudCameraProbeStatusType()"
          show-icon
          :closable="false"
        />
        <div v-if="cloudCameraProbeResult" class="cloud-camera-probe-grid">
          <span>
            <small>连接类型</small>
            <strong>{{ cloudCameraProbeResult.type || '-' }}</strong>
          </span>
          <span>
            <small>区域</small>
            <strong>{{ cloudCameraProbeResult.region || 'cn' }}</strong>
          </span>
          <span>
            <small>临时标识</small>
            <strong>{{ cloudCameraProbeResult.ttcode_hint || '未返回' }}</strong>
          </span>
          <span>
            <small>视频路数</small>
            <strong>{{ cloudCameraProbeResult.stream_count || 0 }}</strong>
          </span>
          <span>
            <small>节点数量</small>
            <strong>{{ cloudCameraProbeResult.peer_count || 0 }}</strong>
          </span>
          <span>
            <small>认证字段</small>
            <strong>{{ cloudCameraProbeResult.has_authkey && cloudCameraProbeResult.has_password ? '齐全' : '不完整' }}</strong>
          </span>
        </div>
        <el-alert
          v-if="cloudCameraProbeError"
          :title="cloudCameraProbeError"
          type="error"
          show-icon
          :closable="false"
        />
        <p class="cloud-camera-probe-note">
          当前检测会确认拓竹云是否返回 TUTK/远程视频凭据摘要；实时播放需要后端本地 bridge 转换，authkey、密码、stream key 等敏感字段不会返回前端。
        </p>
        <section v-if="cloudCameraProbeStream" class="cloud-camera-live-panel">
          <div class="cloud-camera-live-head">
            <div>
              <strong>实验实时画面</strong>
              <small>{{ cloudCameraProbeStream.reason || (cloudCameraProbeStream.playable ? '本地 bridge 已就绪，可以尝试播放' : '等待配置本地 TUTK bridge') }}</small>
            </div>
            <el-button
              round
              type="primary"
              :disabled="!cloudCameraProbeStream.playable"
              @click="startCloudCameraStream"
            >
              尝试播放
            </el-button>
          </div>
          <div v-if="cloudCameraProbeStream.stages?.length" class="cloud-camera-stage-list">
            <span v-for="stage in cloudCameraProbeStream.stages" :key="stage.key || stage.label" :class="{ ok: stage.ok }">
              <i></i>
              {{ stage.label }}
            </span>
          </div>
          <el-alert
            v-if="cloudCameraProbeStreamError"
            :title="cloudCameraProbeStreamError"
            type="warning"
            show-icon
            :closable="false"
          />
          <div class="cloud-camera-live-frame">
            <img
              v-if="cloudCameraProbeStreamUrl"
              :src="cloudCameraProbeStreamUrl"
              alt="云摄像头实时画面"
              @error="cloudCameraProbeStreamError = '云视频流加载失败，请检查本地 TUTK bridge 输出是否为 MJPEG multipart'"
            />
            <div v-else class="cloud-camera-live-empty">
              <el-icon><VideoCamera /></el-icon>
              <strong>尚未开始播放</strong>
              <small>该区域只用于 TUTK 云视频 bridge 实验。未配置 bridge 时，不会把敏感凭据返回到浏览器。</small>
            </div>
          </div>
        </section>
      </div>
      <template #footer>
        <el-button round @click="cloudCameraProbeVisible = false">关闭</el-button>
        <el-button
          type="primary"
          round
          :icon="Refresh"
          :loading="cloudCameraProbeLoading"
          :disabled="!cloudCameraProbePrinter"
          @click="cloudCameraProbePrinter && openCloudCameraProbe(cloudCameraProbePrinter)"
        >
          重新检测
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="bedTypeDialogVisible" title="维护打印板类型" width="420px" class="bed-type-dialog">
      <div class="bed-type-dialog-body">
        <p>记录这台打印机当前安装的打印板，用于发起打印时给出提示。</p>
        <el-select v-model="bedTypeForm.bed_type" clearable placeholder="请选择或清除维护记录">
          <el-option v-for="option in BED_TYPE_OPTIONS" :key="option.value" :label="option.label" :value="option.value" />
        </el-select>
      </div>
      <template #footer>
        <el-button @click="bedTypeDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="bedTypeSaving" @click="savePrinterBedType">保存打印板</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="orderDialogVisible" title="编辑打印机排序" width="560px">
      <div class="order-list">
        <article
          v-for="(serial, index) in orderSerials"
          :key="serial"
          class="order-row"
          :class="{ dragging: draggingOrderSerial === serial }"
          draggable="true"
          @dragstart="startOrderDrag(serial)"
          @dragend="draggingOrderSerial = ''"
          @dragover.prevent
          @drop.prevent="dropOrder(serial)"
        >
          <span class="order-drag-handle" aria-hidden="true">::</span>
          <div>
            <strong>{{ orderedPrinter(serial)?.name || displaySerial(serial) }}</strong>
            <small>
              {{ orderedPrinter(serial)?.machine_group || '未分组' }} ·
              <button class="serial-mask-button" type="button" :title="serialToggleTitle(serial)" @click.stop="toggleSerialReveal(serial)">
                {{ displaySerial(serial) }}
              </button>
            </small>
          </div>
          <div class="order-actions">
            <el-button size="small" :disabled="index === 0" @click="moveOrder(index, -1)">上移</el-button>
            <el-button size="small" :disabled="index === orderSerials.length - 1" @click="moveOrder(index, 1)">下移</el-button>
          </div>
        </article>
      </div>
      <template #footer>
        <el-button @click="orderDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="orderSaving" @click="savePrinterOrder">保存排序</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="previewDialogVisible" width="720px" align-center class="image-preview-dialog">
      <template #header>
        <div class="drawer-title">
          <strong>{{ imagePreview.title || '模型预览' }}</strong>
          <span>{{ imagePreview.meta }}</span>
        </div>
      </template>
      <div class="image-preview-body">
        <el-image :src="imagePreview.src" fit="contain" />
      </div>
    </el-dialog>

    <el-drawer v-model="cloudDetailVisible" size="680px" class="cloud-detail-drawer">
      <template #header>
        <div class="drawer-title cloud-detail-title">
          <strong>{{ cloudDetailPrinter?.cloud_name || cloudDetailPrinter?.name || '云打印机详情' }}</strong>
          <span v-if="cloudDetailPrinter">
            {{ cloudDetailPrinter.model || 'P1S' }} ·
            <button
              class="serial-mask-button"
              type="button"
              :title="serialToggleTitle(cloudDetailPrinter.serial)"
              @click.stop="toggleSerialReveal(cloudDetailPrinter.serial)"
            >
              {{ displaySerial(cloudDetailPrinter.serial) }}
            </button>
          </span>
        </div>
      </template>
      <div v-loading="cloudDetailLoading" class="cloud-detail-body">
        <div class="cloud-detail-summary">
          <span class="cloud-printer-visual cloud-detail-printer-visual" aria-hidden="true">
            <span class="printer-cabinet">
              <span class="printer-window"></span>
              <span class="printer-gantry"></span>
            </span>
            <span class="printer-base-line"></span>
            <em>P1S</em>
          </span>
          <div>
            <strong>{{ cloudDetailPrinter?.online ? '云端在线' : '未知 / 离线' }}</strong>
            <small>当前固件 {{ cloudDetailFirmware?.current_version || '未读取到版本' }}</small>
          </div>
          <el-tag :type="cloudDetailPrinter?.online ? 'success' : 'info'" effect="light" round>
            {{ cloudDetailPrinter?.online ? '在线' : '离线' }}
          </el-tag>
        </div>

        <el-alert v-if="cloudDetailError" :title="cloudDetailError" type="warning" show-icon :closable="false" />

        <section class="cloud-detail-section cloud-rename-section">
          <div class="cloud-section-head">
            <div>
              <strong>云端名称</strong>
              <small>保存后同步到拓竹云；已导入设备同时更新本地展示名。</small>
            </div>
          </div>
          <div class="cloud-rename-row">
            <el-input v-model="cloudRename" maxlength="80" show-word-limit placeholder="打印机名称" @keyup.enter="saveCloudPrinterName" />
            <el-button type="primary" round :icon="Edit" :loading="cloudRenameSaving" @click="saveCloudPrinterName">保存名称</el-button>
          </div>
        </section>

        <section class="cloud-detail-section cloud-capability-section">
          <div class="cloud-section-head">
            <div>
              <strong>云端只读能力</strong>
              <small>仅在点击后读取，不参与页面定时刷新；视频凭证只展示脱敏摘要。</small>
            </div>
            <el-button
              type="primary"
              round
              :icon="Refresh"
              :loading="cloudCapabilityLoading"
              @click="loadCloudCapabilities"
            >
              {{ cloudCapabilityLoaded ? '刷新云能力' : '读取云能力' }}
            </el-button>
          </div>

          <el-alert
            v-if="cloudCapabilityError"
            :title="cloudCapabilityError"
            type="warning"
            show-icon
            :closable="false"
          />

          <div v-if="cloudCapabilityLoaded" class="cloud-capability-grid">
            <article class="cloud-capability-card cloud-capability-device">
              <div class="cloud-capability-card-head">
                <strong>设备云详情</strong>
                <el-tag type="info" effect="light" round>只读</el-tag>
              </div>
              <div v-if="cloudDeviceInfoEntries.length" class="cloud-capability-fields">
                <span v-for="entry in cloudDeviceInfoEntries" :key="entry.key" class="cloud-capability-field">
                  <small>{{ entry.label }}</small>
                  <strong :title="entry.value">{{ entry.value }}</strong>
                </span>
              </div>
              <el-empty v-else :image-size="54" description="没有可展示的设备字段" />
            </article>

            <article class="cloud-capability-card">
              <div class="cloud-capability-card-head">
                <strong>远程视频凭证</strong>
                <el-tag :type="cloudCameraCredentials?.available ? 'success' : 'info'" effect="light" round>
                  {{ cloudCameraCredentials?.available ? '可用' : '未获取' }}
                </el-tag>
              </div>
              <div class="cloud-capability-metrics">
                <span class="cloud-capability-metric">
                  <small>连接类型</small>
                  <strong>{{ cloudCameraCredentials?.type || '-' }}</strong>
                </span>
                <span class="cloud-capability-metric">
                  <small>区域</small>
                  <strong>{{ cloudCameraCredentials?.region || 'cn' }}</strong>
                </span>
                <span class="cloud-capability-metric cloud-capability-metric-wide">
                  <small>临时标识</small>
                  <strong>{{ cloudCameraCredentials?.ttcode_hint || '未返回' }}</strong>
                </span>
              </div>
              <p class="cloud-capability-note">
                {{ cloudCameraCredentials?.has_authkey && cloudCameraCredentials?.has_password ? '认证字段齐全' : '认证字段不完整或不可用' }}
                · {{ cloudCameraCredentials?.stream_count || 0 }} 路视频 · {{ cloudCameraCredentials?.peer_count || 0 }} 个节点
              </p>
            </article>

            <article class="cloud-capability-card">
              <div class="cloud-capability-card-head">
                <strong>云通知</strong>
                <span class="cloud-capability-count">{{ cloudPayloadCount(cloudNotifications, ['notifications', 'items', 'hits', 'data']) }}</span>
              </div>
              <p class="cloud-capability-note">数据分类：{{ cloudPayloadKeys(cloudNotifications) }}</p>
            </article>

            <article class="cloud-capability-card">
              <div class="cloud-capability-card-head">
                <strong>切片设置与资源</strong>
                <el-tag type="primary" effect="light" round>云端</el-tag>
              </div>
              <div class="cloud-capability-metrics">
                <span class="cloud-capability-metric">
                  <small>设置条目</small>
                  <strong>{{ cloudPayloadCount(cloudSlicerSettings, ['settings', 'items', 'hits', 'data']) }}</strong>
                </span>
                <span class="cloud-capability-metric">
                  <small>资源条目</small>
                  <strong>{{ cloudPayloadCount(cloudSlicerResources, ['resources', 'items', 'hits', 'data']) }}</strong>
                </span>
              </div>
              <p class="cloud-capability-note">
                设置：{{ cloudPayloadKeys(cloudSlicerSettings) }}<br />
                资源：{{ cloudPayloadKeys(cloudSlicerResources) }}
              </p>
            </article>
          </div>

          <div v-else class="cloud-capability-placeholder">
            <strong>尚未读取</strong>
            <small>点击“读取云能力”后，按需查询当前账号的设备、视频、通知和切片资源信息。</small>
          </div>
        </section>

        <section class="cloud-detail-section">
          <div class="cloud-section-head">
            <div>
              <strong>固件详情</strong>
              <small>打印机主控与 {{ cloudDetailFirmware?.ams?.length || 0 }} 个 AMS 组件</small>
            </div>
            <el-button circle :icon="Refresh" title="刷新云详情" :loading="cloudDetailLoading" @click="loadCloudPrinterDetail" />
          </div>

          <div class="cloud-component-grid">
            <article class="cloud-component-card cloud-component-primary">
              <span class="cloud-component-icon">P1S</span>
              <div>
                <small>打印机主控</small>
                <strong>{{ cloudDetailFirmware?.current_version || '版本未知' }}</strong>
              </div>
              <el-tag type="primary" effect="light" round>主设备</el-tag>
            </article>
            <article v-for="component in cloudDetailFirmware?.ams || []" :key="component.unit_id" class="cloud-component-card">
              <span class="cloud-component-icon">AMS</span>
              <div>
                <small>AMS {{ component.unit_id || '0' }} · {{ component.hardware_version || '硬件型号未知' }}</small>
                <strong>{{ component.software_version || '软件版本未知' }}</strong>
              </div>
              <el-tag type="success" effect="light" round>{{ component.tray_count || 0 }} 槽位</el-tag>
            </article>
          </div>

          <div class="cloud-firmware-subhead">
            <strong>云端版本记录</strong>
            <small>{{ cloudDetailFirmware?.releases?.length || 0 }} 条</small>
          </div>
          <div v-if="cloudDetailFirmware?.releases?.length" class="cloud-firmware-list">
            <article v-for="release in cloudDetailFirmware.releases" :key="release.version || release.description" class="cloud-firmware-row">
              <span>
                <strong>{{ release.version || '未知版本' }}</strong>
                <small>{{ release.description || '无版本说明' }}</small>
              </span>
              <el-tag v-if="release.force_update" type="danger" effect="light" round>强制更新</el-tag>
            </article>
          </div>
          <el-empty v-else :image-size="64" description="没有可展示的版本记录" />
        </section>

        <section class="cloud-detail-section">
          <div class="cloud-section-head">
            <div>
              <strong>最近云任务</strong>
              <small>显示最近 20 条，共 {{ cloudDetailTaskTotal }} 条；与本系统打印历史分开。</small>
            </div>
          </div>
          <div v-if="cloudDetailTasks.length" class="cloud-task-list">
            <article v-for="task in cloudDetailTasks" :key="task.task_id || `${task.name}-${task.start_time}`" class="cloud-task-row">
              <el-image
                v-if="task.thumbnail_url"
                :src="task.thumbnail_url"
                :preview-src-list="[task.thumbnail_url]"
                fit="cover"
                class="cloud-task-thumb"
                lazy
                preview-teleported
                hide-on-click-modal
              />
              <div v-else class="cloud-task-thumb cloud-task-thumb-empty"><el-icon><Monitor /></el-icon></div>
              <div class="cloud-task-copy">
                <strong :title="task.name || '未命名云任务'">{{ task.name || '未命名云任务' }}</strong>
                <small>{{ cloudTaskTime(task) }}</small>
                <div class="cloud-task-pills">
                  <el-tag size="small" :type="cloudTaskStatusType(task.status)" effect="light" round>{{ cloudTaskStatusLabel(task.status) }}</el-tag>
                  <span v-if="task.plate_index" class="cloud-task-pill">第 {{ task.plate_index }} 盘</span>
                  <span v-if="task.print_time?.known" class="cloud-task-pill">{{ task.print_time.total_label || durationLabel(task.print_time.total_seconds || 0) }}</span>
                  <span v-if="task.filament_usage?.known" class="cloud-task-pill">{{ task.filament_usage.summary_label }}</span>
                  <span
                    v-for="(material, materialIndex) in cloudMaterials(task)"
                    :key="`cloud-detail-material-${cloudTaskKey(task)}-${materialIndex}`"
                    class="cloud-task-pill cloud-material-pill"
                  >
                    <i :style="{ background: displayColor(material.color, '#f8fafc') }"></i>
                    {{ cloudMaterialLabel(material) }}
                  </span>
                </div>
              </div>
            </article>
          </div>
          <el-empty v-else :image-size="72" description="没有读取到云任务历史" />
        </section>
      </div>
    </el-drawer>

    <el-dialog v-model="cloudHistoryDialogVisible" width="760px" align-center class="cloud-history-dialog">
      <template #header>
        <div class="drawer-title">
          <strong>云任务历史</strong>
          <span v-if="cloudHistoryPrinter">
            {{ cloudHistoryPrinter.name || displaySerial(cloudHistoryPrinter.serial) }} ·
            <button
              class="serial-mask-button"
              type="button"
              :title="serialToggleTitle(cloudHistoryPrinter.serial)"
              @click.stop="toggleSerialReveal(cloudHistoryPrinter.serial)"
            >
              {{ displaySerial(cloudHistoryPrinter.serial) }}
            </button>
          </span>
        </div>
      </template>
      <div v-loading="cloudHistoryLoading" class="cloud-history-body">
        <div class="cloud-section-head cloud-history-head">
          <div>
            <strong>云任务历史</strong>
            <small>每页 20 条，共 {{ cloudHistoryTaskTotal }} 条；与本系统模型打印历史分开。</small>
          </div>
          <el-button circle :icon="Refresh" title="刷新云任务历史" :loading="cloudHistoryLoading" @click="loadCloudTaskHistory" />
        </div>
        <el-alert
          v-if="!cloudHistoryStatusChecked || cloudHistoryStatusError || printerCloudReprintBlockReason(cloudHistoryPrinter)"
          :title="printerCloudReprintBlockReason(cloudHistoryPrinter) || '目标打印机状态可用于云历史重打'"
          :type="printerCloudReprintBlockReason(cloudHistoryPrinter) ? 'warning' : 'success'"
          show-icon
          :closable="false"
        />
        <el-alert v-if="cloudHistoryError" :title="cloudHistoryError" type="warning" show-icon :closable="false" />
        <div v-if="cloudHistoryTasks.length" class="cloud-task-list cloud-history-task-list">
          <article v-for="task in cloudHistoryTasks" :key="task.task_id || `${task.name}-${task.start_time}`" class="cloud-task-row">
            <el-image
              v-if="task.thumbnail_url"
              :src="task.thumbnail_url"
              :preview-src-list="[task.thumbnail_url]"
              fit="cover"
              class="cloud-task-thumb"
              lazy
              preview-teleported
              hide-on-click-modal
            />
            <div v-else class="cloud-task-thumb cloud-task-thumb-empty"><el-icon><Monitor /></el-icon></div>
            <div class="cloud-task-copy">
              <strong :title="task.name || '未命名云任务'">{{ task.name || '未命名云任务' }}</strong>
              <small>{{ cloudTaskTime(task) }}</small>
              <div class="cloud-task-pills">
                <el-tag size="small" :type="cloudTaskStatusType(task.status)" effect="light" round>{{ cloudTaskStatusLabel(task.status) }}</el-tag>
                <span v-if="task.plate_index" class="cloud-task-pill">第 {{ task.plate_index }} 盘</span>
                <span v-if="task.print_time?.known" class="cloud-task-pill">{{ task.print_time.total_label || durationLabel(task.print_time.total_seconds || 0) }}</span>
                <span v-if="task.filament_usage?.known" class="cloud-task-pill">{{ task.filament_usage.summary_label }}</span>
                <span
                  v-for="(material, materialIndex) in cloudMaterials(task)"
                  :key="`cloud-material-${cloudTaskKey(task)}-${materialIndex}`"
                  class="cloud-task-pill cloud-material-pill"
                  :title="material.filament_id || material.type || '未知材质'"
                >
                  <i :style="{ background: displayColor(material.color, '#f8fafc') }"></i>
                  {{ cloudMaterialLabel(material) }}
                </span>
              </div>
              <div class="cloud-task-reprint" v-if="task.task_id">
                <el-tooltip
                  :disabled="!cloudTaskReprintDisabled(task)"
                  :content="cloudTaskReprintTip(task)"
                  placement="top"
                >
                  <span>
                    <el-button
                      size="small"
                      round
                      type="warning"
                      :icon="VideoPlay"
                      :disabled="cloudTaskReprintDisabled(task)"
                      :loading="cloudHistoryReprintLoading[cloudTaskKey(task)]"
                      @click="openCloudReprintDialog(task)"
                    >{{ cloudHistoryReprintSubmitted[cloudTaskKey(task)] ? '任务已提交' : '云端再次打印' }}</el-button>
                  </span>
                </el-tooltip>
                <el-tooltip :content="cloudTaskMakerWorldTip(task)" placement="top">
                  <span>
                    <el-button
                      size="small"
                      round
                      type="primary"
                      plain
                      :icon="Download"
                      :disabled="!task.makerworld_export_available"
                      :loading="cloudHistoryMWExporting[cloudTaskKey(task)]"
                      @click="downloadCloudTaskMakerWorld(task)"
                    >导出 MW-3MF</el-button>
                  </span>
                </el-tooltip>
                <el-tooltip :content="task.makerworld_url ? `打开 MakerWorld 模型 #${task.makerworld_model_id || task.model_id || ''}` : '该任务没有可拼接的 MakerWorld 模型链接'" placement="top">
                  <span>
                    <el-button
                      size="small"
                      round
                      plain
                      :icon="Connection"
                      :disabled="!task.makerworld_url"
                      @click="openMakerWorldModel(task)"
                    >MakerWorld</el-button>
                  </span>
                </el-tooltip>
                <small>实验性功能，点击后先预览参数并进行二次确认。</small>
              </div>
            </div>
          </article>
        </div>
        <el-empty v-else-if="!cloudHistoryLoading" :image-size="84" description="没有读取到云任务历史" />
        <div v-if="cloudHistoryTaskTotal > cloudHistoryPageSize" class="cloud-history-pagination model-pagination-wrap">
          <el-pagination
            :current-page="cloudHistoryPage"
            :page-count="cloudHistoryPageCount"
            :page-size="cloudHistoryPageSize"
            background
            layout="total, prev, pager, next, jumper"
            :total="cloudHistoryTaskTotal"
            @current-change="changeCloudHistoryPage"
          />
        </div>
      </div>
      <template #footer>
        <el-button round @click="cloudHistoryDialogVisible = false">关闭</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="cloudReprintDialogVisible"
      class="cloud-reprint-dialog"
      width="min(620px, calc(100vw - 24px))"
      :close-on-click-modal="false"
      append-to-body
    >
      <template #header>
        <div class="drawer-title">
          <strong>云端再次打印</strong>
          <span>{{ cloudReprintPreview?.task_name || cloudReprintTask?.name || '历史任务' }}</span>
        </div>
      </template>
      <div class="cloud-reprint-body">
        <div class="cloud-reprint-summary">
          <span>目标 <strong>{{ cloudHistoryPrinter ? printerDisplayName(cloudHistoryPrinter) : '-' }}</strong></span>
          <span>第 <strong>{{ cloudReprintPreview?.plate_index || cloudReprintTask?.plate_index || '?' }}</strong> 盘</span>
          <span>打印板 <strong>{{ bedTypeLabel(cloudReprintPreview?.bed_type || cloudReprintTask?.bed_type || '') }}</strong></span>
        </div>
        <el-alert
          v-if="cloudReprintPreview?.target_status"
          :title="cloudReprintPreview.target_status.printable ? '已收到打印机实时状态，当前允许下发' : (cloudReprintPreview.target_status.reason || '当前状态不允许下发')"
          :type="cloudReprintPreview.target_status.printable ? 'success' : 'warning'"
          show-icon
          :closable="false"
        />

        <section class="cloud-reprint-section">
          <div class="cloud-reprint-section-head">
            <strong>耗材来源与通道</strong>
            <small>通道变化会同步重建完整 AMS 映射。</small>
          </div>
          <div class="cloud-reprint-origin-grid">
            <span>
              <small>耗材来源</small>
              <strong>{{ cloudReprintPreview?.use_ams ? '历史 AMS 配置' : '历史外挂耗材配置' }}</strong>
            </span>
            <span>
              <small>历史通道</small>
              <strong>{{ cloudReprintPreview?.ams_mapping?.length ? cloudReprintPreview.ams_mapping.join(' / ') : '未指定' }}</strong>
            </span>
          </div>
          <el-segmented
            v-model="cloudReprintUseAMS"
            :options="[{ label: 'AMS', value: true }, { label: '外挂耗材', value: false }]"
            @change="ensureCloudReprintMapping"
          />
          <div v-if="cloudReprintUseAMS" class="cloud-reprint-mapping-list">
            <label v-for="(_, index) in cloudReprintMapping" :key="index" class="cloud-reprint-mapping-row">
              <span>{{ cloudMaterials(cloudReprintPreview || cloudReprintTask)[index]?.type || `耗材 ${index + 1}` }}</span>
              <el-select v-model="cloudReprintMapping[index]" placeholder="选择 AMS 通道">
                <el-option
                  v-for="option in cloudReprintAMSOptions"
                  :key="`${index}-${amsOptionValue(option)}`"
                  :label="amsOptionLabel(option)"
                  :value="amsOptionValue(option)"
                >
                  <div class="ams-option-row">
                    <span class="ams-option-swatch" :style="{ background: displayColor(option.color) }"></span>
                    <span class="ams-option-text">
                      <strong>{{ option.label || `AMS ${option.raw_id}` }}</strong>
                      <small>{{ [option.type, option.name].filter(Boolean).join(' · ') || '耗材信息待同步' }}</small>
                    </span>
                  </div>
                </el-option>
              </el-select>
            </label>
            <el-alert v-if="!cloudReprintAMSOptions.length" title="尚未读取到 AMS 通道，请刷新打印机状态或改用外挂耗材。" type="warning" show-icon :closable="false" />
          </div>
          <div v-else class="cloud-reprint-external-note">
            本次使用外挂耗材
            <strong v-if="cloudReprintPreview?.external_option?.type">{{ cloudReprintPreview.external_option.type }}</strong>
            <span v-else>（当前材质未同步）</span>
          </div>
          <div class="cloud-reprint-materials">
            <small>历史任务材质</small>
            <div v-if="cloudMaterials(cloudReprintPreview || cloudReprintTask).length" class="cloud-reprint-material-pills">
              <span
                v-for="(material, materialIndex) in cloudMaterials(cloudReprintPreview || cloudReprintTask)"
                :key="`cloud-reprint-material-${materialIndex}`"
                class="cloud-material-pill"
              >
                <i :style="{ background: displayColor(material.color, '#f8fafc') }"></i>
                <strong>{{ cloudMaterialLabel(material) }}</strong>
              </span>
            </div>
            <span v-else class="cloud-reprint-material-empty">未从云历史解析到材质</span>
          </div>
          <el-alert
            :title="cloudReprintSelectionValidation.summary || '当前耗材状态无法校验，请人工核对'"
            :type="cloudValidationType(cloudReprintSelectionValidation)"
            show-icon
            :closable="false"
          />
          <div v-if="cloudReprintSelectionValidation.checks?.length" class="cloud-reprint-validation-list">
            <span
              v-for="check in cloudReprintSelectionValidation.checks"
              :key="String(check.channel)"
              :class="['cloud-validation-pill', { matched: check.matched, failed: !check.matched }]"
            >
              {{ check.channel_label }} · {{ check.required || '未知' }} / {{ check.actual || '未读取' }}
            </span>
          </div>
        </section>

        <section class="cloud-reprint-section">
          <div class="cloud-reprint-section-head">
            <strong>打印前操作</strong>
            <small>P1S 支持自动调平和延时摄影。</small>
          </div>
          <div class="cloud-reprint-checks">
            <el-checkbox v-model="cloudReprintBedLeveling">自动调平</el-checkbox>
            <el-checkbox v-model="cloudReprintTimelapse">延时摄影</el-checkbox>
          </div>
          <el-alert title="提交后请观察下载、换料、调平和加热阶段；接口返回 submitted 不代表已经进入首层打印。" type="warning" show-icon :closable="false" />
        </section>
      </div>
      <template #footer>
        <el-button round :disabled="cloudReprintSubmitting" @click="cloudReprintDialogVisible = false">取消</el-button>
        <el-button
          round
          type="warning"
          :icon="VideoPlay"
          :loading="cloudReprintSubmitting"
          :disabled="Boolean(cloudReprintSelectionValidation.blocking || cloudReprintPreview?.target_status?.printable === false)"
          @click="submitCloudReprint"
        >确认并真实打印</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="resultDrawerVisible" size="560px">
      <template #header>
        <div class="drawer-title">
          <strong>{{ lastResult?.title || '最近操作' }}</strong>
          <span>{{ lastResult?.at || '' }} · {{ lastResult?.ok ? '成功' : '失败' }}</span>
        </div>
      </template>
      <div class="result-drawer">
        <div class="result-actions">
          <el-button size="small" type="primary" plain :disabled="!lastResult" @click="copyLastResult">复制 JSON</el-button>
          <el-button size="small" plain :disabled="!lastResult" @click="clearLastResult">清空</el-button>
        </div>
        <el-alert
          title="敏感字段已脱敏"
          type="info"
          show-icon
          :closable="false"
        />
        <pre>{{ resultText() }}</pre>
      </div>
    </el-drawer>
  </el-container>
</template>
