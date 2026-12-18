export type Tray = {
  id?: string;
  raw_id?: string;
  active?: boolean;
  installed?: boolean;
  type?: string;
  name?: string;
  label?: string;
  color?: string;
  color_text?: string;
  color_label?: string;
};

export type Printer = {
  serial: string;
  name?: string;
  model?: string;
  host?: string;
  online?: boolean;
  machine_group?: string;
  bed_type?: string;
  local_mqtt_enabled?: boolean;
  snapshot_enabled?: boolean;
  storage_enabled?: boolean;
  connection?: { source?: string; label?: string; class?: string };
  offline?: { error?: string };
  job?: {
    active?: boolean;
    name?: string;
    file?: string;
    progress?: number;
    remaining_minutes?: number;
    current_layer?: number;
    total_layers?: number;
    thumbnail_url?: string;
    started_at?: string;
    started_at_source?: string;
    status?: { state?: string; label?: string; class?: string };
    cloud_task?: {
      bed_type?: string;
      print_time?: PrintTime;
      filament_usage?: FilamentUsage;
    };
  };
  temperature?: { nozzle?: number | null; nozzle_target?: number | null; bed?: number | null; bed_target?: number | null };
  nozzle?: { type?: string; type_label?: string; diameter?: number | null };
  speed?: { level?: number; label?: string; percent?: number };
  light?: { on?: boolean };
  fans?: Array<{ key?: string; label?: string; percent?: number; raw?: number | null; known?: boolean }>;
  hms?: { active?: boolean; count?: number; label?: string; items?: Array<{ hms_code?: string; message?: string | { known?: boolean; source?: string; title?: string; description?: string; suggestion?: string } }> };
  ams_units?: Array<{ id?: string; temp?: string; humidity?: string; trays?: Tray[] }>;
  external_spool?: Tray | null;
};

export type PrintTime = { known?: boolean; total_label?: string; model_label?: string; total_seconds?: number };
export type FilamentUsage = { known?: boolean; summary_label?: string; weight_g?: number; length_m?: number };
export type EventItem = { id?: number; serial?: string; kind?: string; message?: string; created_at?: string };
export type Dashboard = {
  ok?: boolean;
  session?: { uid?: string | number; username?: string; display_name?: string; has_access_token?: boolean } | null;
  cloud_accounts?: CloudAccount[];
  groups?: Array<{ name: string; count: number }>;
  selected_group?: string;
  printers?: Printer[];
  events?: EventItem[];
};

export type CloudAccount = {
  uid?: string | number;
  username?: string;
  display_name?: string;
  saved_at?: string;
  active?: boolean;
  printer_count?: number;
  has_access_token?: boolean;
};

export type CloudPrinter = {
  serial: string;
  name?: string;
  cloud_name?: string;
  model?: string;
  online?: boolean;
  imported?: boolean;
};

export type CloudAccountPayload = {
  ok?: boolean;
  session?: { uid?: string | number; username?: string; display_name?: string; has_access_token?: boolean; saved_at?: string } | null;
  accounts?: CloudAccount[];
  cloud_accounts?: CloudAccount[];
  cloud_printer_cache?: { printers?: CloudPrinter[]; refreshed_at?: string; last_error?: string };
};

export type ModelVersion = {
  id?: number;
  version_no?: number;
  display_name?: string;
  notes?: string;
  original_filename?: string;
  bed_type?: string;
  nozzle?: { diameter?: number; type_label?: string };
  printer_model?: { label?: string; model?: string };
  filaments?: Array<{ type?: string; color?: string; preset?: string; name?: string }>;
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
  history?: {
    job_count?: number;
    success_count?: number;
    failed_count?: number;
    jobs?: ModelPrintJob[];
  };
};

export type ModelPrintJobItem = { serial?: string; printer_name?: string; status?: string; error?: string };
export type ModelPrintJob = { id?: number; status?: string; total_count?: number; success_count?: number; failed_count?: number; created_at?: string; completed_at?: string; items?: ModelPrintJobItem[] };

export type ModelItem = {
  id: number;
  name: string;
  group_name?: string;
  tags?: string[];
  collection_id?: number | null;
  version_count?: number;
  latest_version?: ModelVersion;
  versions?: ModelVersion[];
  total_print_jobs?: number;
  total_success_count?: number;
  total_failed_count?: number;
  print_history?: { total_jobs?: number; success_count?: number; failed_count?: number };
};

export type ModelCollection = {
  id: number;
  name: string;
  description?: string;
  model_count?: number;
  preview_models?: ModelItem[];
};

export type ModelsPayload = {
  ok?: boolean;
  models?: ModelItem[];
  groups?: Array<{ name: string; count: number }>;
  tags?: Array<{ name: string; count: number }>;
  collections?: ModelCollection[];
};



export type AmsOption = { raw_id?: string; label?: string; type?: string; name?: string; color?: string; color_text?: string; external?: boolean };
export type StorageFile = {
  path?: string;
  name?: string;
  size_label?: string;
  modified?: string;
  thumbnail_url?: string;
  printable?: boolean;
  bed_type?: string;
  plate_gcode?: string;
  nozzle?: { label?: string; diameter?: number; known?: boolean };
  filaments?: Array<{ type?: string; color?: string; preset?: string; name?: string }>;
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
};
export type StoragePayload = {
  print_block_reason?: string;
  ok?: boolean;
  files?: StorageFile[];
  last_read_at?: string;
  last_error?: string;
  next_offset?: number;
  has_more?: boolean;
  ams_options?: AmsOption[];
};
export type CloudTask = {
  task_id?: string;
  instance_id?: string;
  model_id?: string;
  design_id?: string;
  makerworld_model_id?: string;
  makerworld_url?: string;
  name?: string;
  status?: string;
  thumbnail_url?: string;
  plate_index?: number;
  bed_type?: string;
  start_time?: string;
  end_time?: string;
  reprintable?: boolean;
  print_time?: PrintTime;
  filament_usage?: FilamentUsage;
  materials?: Array<{ type?: string; color?: string; used_g?: number; channel?: number }>;
  makerworld_export_available?: boolean;
  makerworld_export_label?: string;
};
export type CloudReprintPreview = {
  task_name?: string;
  plate_index?: number;
  bed_type?: string;
  use_ams?: boolean;
  ams_mapping?: number[];
  materials?: Array<{ type?: string; color?: string; used_g?: number; channel?: number }>;
  ams_options?: AmsOption[];
  external_option?: AmsOption | null;
  filament_validation?: { blocking?: boolean; summary?: string; status?: string };
};

export type BatchPrinterItem = {
  printer?: Printer & { print_status?: string; has_access_code?: boolean };
  eligible?: boolean;
  reasons?: string[];
  warnings?: string[];
  job_status?: { state?: string; label?: string };
  current_nozzle?: { diameter?: number; type?: string };
  ams_options?: AmsOption[];
  requirements?: {
    nozzle?: { diameter?: number; label?: string; known?: boolean };
    filaments?: Array<{ type?: string; color?: string; preset?: string; name?: string }>;
    bed_type?: string;
    printer_model?: { model?: string; label?: string; known?: boolean };
    print_time?: PrintTime;
    filament_usage?: FilamentUsage;
  };
  snapshot_enabled?: boolean;
};

export type BatchPrintPrepare = {
  ok?: boolean;
  model?: ModelItem;
  version?: ModelVersion;
  printers?: BatchPrinterItem[];
};

export type BatchPrintOptions = {
  bed_leveling: boolean;
  flow_cali: boolean;
  vibration_cali: boolean;
  timelapse: boolean;
};

export type BatchPrintResult = {
  ok?: boolean;
  status?: string;
  success_count?: number;
  failed_count?: number;
  results?: Array<{ serial?: string; printer_name?: string; ok?: boolean; error?: string; result?: { error?: string } }>;
};

export type AIDetectionState = {
  serial?: string;
  enabled?: boolean;
  last_status?: "normal" | "spaghetti" | "suspect_spaghetti" | "unknown" | string;
  last_description?: string;
  last_reason?: string;
  last_confidence?: number | null;
  last_checked_at?: string;
  error?: string;
};

export type AIDetectionLog = {
  id?: number;
  serial?: string;
  status?: "normal" | "spaghetti" | "suspect_spaghetti" | "unknown" | string;
  description?: string;
  reason?: string;
  confidence?: number | null;
  error?: string;
  checked_at?: string;
  created_at?: string;
  frame_image_url?: string;
  reference_image_url?: string;
  frame_image_available?: boolean;
  frame_captured_at?: string;
  reference_image_source?: string;
  reference_image_skipped_reason?: string;
  image_storage_error?: string;
};

export type ModelImportPreview = {
  summary?: { model_count?: number; version_count?: number; importable_version_count?: number; duplicate_version_count?: number; warning_count?: number };
  models?: Array<{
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
    versions?: Array<{ version_no?: number; original_filename?: string; display_name?: string; importable?: boolean; duplicate?: boolean; duplicate_reason?: string; warning?: string }>;
  }>;
};

export type LibraryPlate = NonNullable<ModelItem['latest_version']> & {index:number;name?:string;thumbnail:string;plate_gcode?:string;printable:boolean;reason:string};
