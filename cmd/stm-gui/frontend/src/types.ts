export type NavTab = "home" | "add" | "manage" | "depots" | "cloud" | "fixes" | "settings";

export interface ProgressEvent {
  level: "info" | "pass" | "warn" | "fail" | "step";
  message: string;
  step?: number;
  total?: number;
}

export interface ProgressPayload {
  task: string;
  event: ProgressEvent;
}

export interface DownloadState {
  state?: string;
  detail?: string;
  bytes_to_download?: number;
  size_on_disk?: number;
  last_checked?: string;
}

export interface SaveState {
  ready: boolean;
  provider?: string;
  account_id?: string;
  issues?: string[];
  warnings?: string[];
  last_checked?: string;
}

export interface AchievementState {
  ready: boolean;
  checked_app_ids?: number[];
  schema_present?: Record<number, boolean>;
  skipped?: Record<number, string>;
  issues?: string[];
  last_checked?: string;
}

export interface LibraryGameSummary {
  app_id: number;
  name: string;
  installed: boolean;
  download: DownloadState;
  saves: SaveState;
  achievements: AchievementState;
  last_verified?: string;
}

export interface DLCEntry {
  app_id: number;
  name: string;
  selected: boolean;
}

export interface DepotValue {
  Value: string;
  Source: string;
  Stale: boolean;
}

export interface DepotPlanEntry {
  ID: number;
  Role: string;
  Size: number;
  Download: number;
  Branch: string;
  OSList: string[] | null;
  Language: string;
  Arch: string;
  DLCAppID: number;
  Shared: boolean;
  Blacklisted: boolean;
  DepotFromApp: number;
  Key: DepotValue;
  Manifest: DepotValue;
  Runnable: boolean;
  Native: boolean;
  Disabled: boolean;
  Selected: boolean;
  Reason: string;
}

export interface DepotPlan {
  AppID: number;
  Platform: string;
  Depots: DepotPlanEntry[] | null;
  Selected: Record<number, boolean> | null;
  Alternatives: Record<number, boolean> | null;
  Warnings: string[] | null;
}

export interface PlannerDepot {
  depot_id: string;
  key_ready: boolean;
  manifest_ready: boolean;
  key_source?: string;
  manifest_source?: string;
  selected?: boolean;
  runnable?: boolean;
  native?: boolean;
}

export interface PlannerPlan {
  app_id: number;
  name?: string;
  type?: string;
  language?: string;
  dlc_ids?: number[];
  depots: PlannerDepot[];
  registered: boolean;
  saves_ready: boolean;
  achievements_ready: boolean;
  install_state: string;
  install_detail?: string;
  actions?: string[];
  warnings?: string[];
}

export interface PreflightAction {
  label: string;
  command?: string;
  url?: string;
  tui_key?: string;
}

export interface PreflightCheck {
  id: string;
  area: string;
  severity: "info" | "warning" | "blocking";
  title: string;
  detail: string;
  actions?: PreflightAction[];
}

export interface PreflightReport {
  checks: PreflightCheck[];
  has_blocking: boolean;
  has_warnings: boolean;
}

export interface GameDetails {
  app_id: number;
  name: string;
  type: string;
  short_description?: string;
  header_image?: string;
  release_date?: string;
  developers?: string[];
  publishers?: string[];
  owned_or_family: boolean;
  dlcs: DLCEntry[];
  depot_plan: DepotPlan;
  plan: PlannerPlan;
  preflight: PreflightReport;
  schema_fetch_enabled: boolean;
}

export interface SearchItem {
  id: number;
  name: string;
  type?: string;
  price?: string;
}

export interface HubcapLibraryGame {
  game_id: string;
  game_name: string;
  manifest_available: boolean;
  manifest_updated: string;
  manifest_size: number;
  app_type: string;
}

export interface PackageInfo {
  PackageID: number;
  Name: string;
  Apps: { AppID: number; Name: string }[];
}

export interface LuaImportPreview {
  source: string;
  app_id: number;
  app_name: string;
  sha256: string;
  sha256_short: string;
  build_id?: string;
  auto_lock: boolean;
  effective_lock: boolean;
  active_pin_count: number;
  depot_key_count: number;
  app_token_count: number;
  dlc_app_ids?: number[];
  dlc_names?: Record<number, string>;
  blacklisted_depots?: number[];
  matched_manifests: number;
}

export interface AddGameRequest {
  app_id?: number;
  import_source?: string;
  override_name?: string;
  lock_override: number;
  auto_install: boolean;
  post_install: boolean;
  library_only: boolean;
  strict: boolean;
  allow_incomplete: boolean;
  metadata_priority?: string;
  no_provider_preflight: boolean;
  hubcap_mode?: string;
  ryuu_branch?: string;
  ignore_metadata_budget: boolean;
  selected_dlcs?: number[];
  selected_depots?: Record<number, boolean>;
  selection_authoritative: boolean;
}

export interface HandoffResult {
  appid: number;
  app_name: string;
  dlc_app_ids?: number[];
  dlc_sources?: Record<string, number>;
  dlcs_added: number;
  keys_added: number;
  manifests_added: number;
  manifests_seeded: number;
  mrcs_resolved: number;
  plugins_deployed: number;
  plugins_changed?: number;
  hubcap_status?: string;
  luatools_status?: string;
  ryuu_status?: string;
  metadata_priority?: string;
  metadata_fallback?: string;
  metadata_warning?: string;
  missing_depots?: number[];
  saves_ready: boolean;
  achievements_ready: boolean;
  assurance_issues?: string[];
  config_saved: boolean;
  pipe_sent: boolean;
  auto_install: boolean;
}

export interface NativeInstallStatus {
  Started: boolean;
  Complete: boolean;
  BytesToDownload: number;
  SizeOnDisk: number;
  Detail: string;
}

export interface SaveStatus {
  ready: boolean;
  issues?: string[];
  warnings?: string[];
  provider?: string;
  authenticated: boolean;
  account_id?: string;
}

export interface AchievementStatus {
  ready: boolean;
  issues?: string[];
  warnings?: string[];
  steam_dir?: string;
  base_app_id: number;
  checked_app_ids?: number[];
  schema_present?: Record<number, boolean>;
  skipped?: Record<number, string>;
}

export interface AddGameResult {
  app_id: number;
  app_name: string;
  import_note?: string;
  preflight: PreflightReport;
  handoff?: HandoffResult;
  install_status?: NativeInstallStatus;
  install_complete: boolean;
  install_started: boolean;
  install_error?: string;
  saves: SaveStatus;
  achievements: AchievementStatus;
  post_tasks?: string[];
  post_error?: string;
}

export interface VerifyResult {
  app_id: number;
  app_name: string;
  installed: boolean;
  download: DownloadState;
  saves: SaveStatus;
  achievements: AchievementStatus;
  passed: boolean;
}

export interface RepairResult {
  app_id: number;
  app_name: string;
  handoff?: HandoffResult;
  installed: boolean;
  download: DownloadState;
  saves: SaveStatus;
  achievements: AchievementStatus;
  passed: boolean;
}

export interface PostInstallResult {
  AppID: number;
  Tasks: string[];
}

export interface AchievementGenerationResult {
  app_id: number;
  game_name: string;
  achievement_count: number;
  schema_written: boolean;
  stats_written_count: number;
  skipped: boolean;
}

export interface ProviderBudgetSnapshot {
  provider: string;
  configured: boolean;
  used: number;
  limit: number;
  fresh_cache: number;
  stale_cache: number;
}

export interface HubcapAccountStats {
  user_id: string;
  username: string;
  daily_usage: number;
  daily_limit: number;
  role_daily_limit: number;
  custom_api_limit: number;
  using_custom_api_limit: boolean;
  api_key_expires_at: string;
  can_make_requests: boolean;
}

export interface HubcapHealth {
  status: string;
  api_version: string;
}

export interface HubcapGenerationUsage {
  single: { usage: number; limit: number; remaining: number };
  bundle: { usage: number; limit: number; remaining: number };
  workshop: { usage: number; limit: number; remaining: number };
  steam_service_ready: boolean;
}

export interface MetadataOverview {
  priority: string;
  provider_order: string[];
  last_fallback?: string;
  hubcap_budget_mode: string;
  hubcap_health?: HubcapHealth;
  hubcap_health_error?: string;
  hubcap_stats?: HubcapAccountStats;
  hubcap_stats_error?: string;
  hubcap_gen_usage?: HubcapGenerationUsage;
  hubcap_gen_error?: string;
  providers: ProviderBudgetSnapshot[];
}

export interface HubcapManifestContents {
  app_id: string;
  zip_exists: boolean;
  manifest_count: number;
  manifests: { depot_id: string; manifest_id: string; filename: string }[];
  file_size: number;
  last_modified: string;
}

export interface HubcapUpdate {
  AppID: number;
  Name: string;
  Status: string;
  PreviousUpdated: string;
  CurrentUpdated: string;
  LastModified: string;
  AddedDepots: number[] | null;
  RemovedDepots: number[] | null;
  ChangedDepots: number[] | null;
  Err: unknown;
}

export interface HubcapApplyResult {
  app_id: number;
  success: boolean;
  error?: string;
  updated?: HubcapUpdate;
}

export interface MetadataExplainResult {
  app_id: number;
  priority: string;
  order: string[];
  hubcap_status?: {
    app_id: string;
    game_name: string;
    status: string;
    manifest_file_exists: boolean;
    file_size: number;
    file_modified: string;
    file_age_days: number;
    needs_update: boolean;
    update_reason: string;
  };
  hubcap_error?: string;
  hubcap_depots?: string[];
  depot_plan: DepotPlan;
}

export interface ManifestRepairResult {
  app_id: number;
  depot_id: number;
  manifest_id: string;
  caches_written: number;
  pinned_in_config: boolean;
  warning?: string;
}

export interface CloudApp {
  AppID: number;
  Name: string;
  AccountID?: string;
  RemoteUpdated?: string;
}

export interface CloudStatus {
  Provider: string;
  Authenticated: boolean;
  StorageRoot: string;
  CLIPath: string;
  CLIInstalled: boolean;
  AccountID: string;
  Apps: CloudApp[];
  ScanState?: string;
  ScannedAt?: string;
  LastChecked: string;
}

export interface CloudConfig {
  provider: string;
  remote_provider?: string;
  stats_sync_enabled: boolean;
  sync_achievements: boolean;
  sync_playtime: boolean;
  token_path?: string;
  token_paths?: Record<string, string>;
  sync_path?: string;
}

export interface CloudReadyStatus {
  mode: "configured" | "local-only" | "unavailable";
  reason?: string;
  library_path?: string;
  provider?: string;
  storage_root?: string;
  sls_cloud_disabled: boolean;
  cloud_sync_ready: boolean;
  override_used?: boolean;
}

export interface QueuedPublish {
  app_id: number;
  queued_at: string;
  attempts: number;
  last_error?: string;
}

export interface CloudOverview {
  status: CloudStatus;
  ready: CloudReadyStatus;
  config?: CloudConfig;
  pending_queue?: QueuedPublish[];
}

export interface CloudLoginResult {
  provider: string;
  token_path: string;
  auth_url?: string;
  browser_opened: boolean;
}

export interface CloudLogoutResult {
  provider: string;
  token_path: string;
  token_removed: boolean;
  revoked: boolean;
  revoke_error?: string;
  remaining_providers?: string[];
}

export interface ExcludeOwnedResult {
  public_family_accounts: number;
  owned_apps_cached: number;
  removed_count: number;
}

export interface PruneItem {
  app_id: number;
  app_name: string;
  file_count: number;
  has_payload: boolean;
  action: "would_remove" | "removed" | "kept_with_data" | "failed";
  error?: string;
}

export interface PruneReport {
  account_id: string;
  provider: string;
  dry_run: boolean;
  managed_count: number;
  remote_count: number;
  pruned_count: number;
  kept_with_data: number;
  failed_count: number;
  items: PruneItem[];
}

export interface CloudSyncResult {
  Success: boolean;
  AppID: number;
  AppName: string;
  Message: string;
}

export interface CloudPublishResult {
  Success: boolean;
  AppID: number;
  AppName: string;
  Message: string;
  CNPublished: boolean;
  Drained: boolean;
}

export interface SteamSystemStatus {
  SteamRunning: boolean;
  SteamPIDs: number[] | null;
  SLSsteamInjected: boolean;
  PipeAvailable: boolean;
  FileWatcherHealthy: boolean;
  ConfigDir: string;
  LogPath: string;
}

export interface SystemOverview {
  version: string;
  active_arch: string;
  installed_at?: string;
  latest_snapshot?: string;
  wrapper_path: string;
  wrapper_deployed: boolean;
  local_bin_in_path: boolean;
  steam_dir?: string;
  steam_system: SteamSystemStatus;
  cloud_injected: boolean;
  cloud_ready: CloudReadyStatus;
  steam_client_version?: string;
  steam_client_channel?: string;
  compatible_client_version?: string;
  client_version_match: boolean;
}

export interface DoctorAction {
  label?: string;
  command?: string;
  text?: string;
}

export interface DoctorCheck {
  id: string;
  category: string;
  title?: string;
  detail: string;
  severity: "pass" | "info" | "warn" | "fail";
  counted_issue: boolean;
  actions?: DoctorAction[];
}

export interface DoctorReport {
  checks: DoctorCheck[];
  issue_count: number;
  healthy: boolean;
}

export interface UpdateCheckResult {
  current_version: string;
  latest_version?: string;
  update_available: boolean;
  commit_message?: string;
  repo_url?: string;
}

export interface ConfigSnapshot {
  hubcap_key_masked: string;
  hubcap_configured: boolean;
  ryuu_key_masked: string;
  ryuu_configured: boolean;
  steam_api_key_masked: string;
  steam_api_configured: boolean;
  luatools_masked: string;
  luatools_configured: boolean;
  metadata_priority: string;
  hubcap_budget_mode: string;
  configured_providers: string[];
  last_metadata_fallback?: string;
  cached_depot_keys_count: number;
}

export interface SupportBundle {
  report: string;
  log_tail: string;
}

export interface CreditsInfo {
  upstream: {
    Name: string;
    Role: string;
    URL: string;
    Description: string;
  }[];
  testers: string[];
}

export interface HostEnvironment {
  os_name: string;
  desktop: string;
  session_type: string;
  has_7z: boolean;
  flatpak_steam: boolean;
  snap_steam: boolean;
  steam_dir?: string;
  config_dir: string;
  data_dir: string;
}
