import type {
  AddGameRequest,
  AddGameResult,
  AchievementGenerationResult,
  CloudLoginResult,
  CloudLogoutResult,
  CloudOverview,
  CloudPublishResult,
  CloudSyncResult,
  ConfigSnapshot,
  CreditsInfo,
  DoctorReport,
  ExcludeOwnedResult,
  GameDetails,
  HostEnvironment,
  HubcapApplyResult,
  HubcapLibraryGame,
  HubcapManifestContents,
  HubcapUpdate,
  LibraryGameSummary,
  LuaImportPreview,
  ManifestRepairResult,
  MetadataExplainResult,
  MetadataOverview,
  PackageInfo,
  PostInstallResult,
  ProgressPayload,
  PruneReport,
  RepairResult,
  SearchItem,
  SupportBundle,
  SystemOverview,
  UpdateCheckResult,
  VerifyResult
} from "./types";

interface WailsAppBridge {
  ListLibrary(): Promise<LibraryGameSummary[]>;
  SearchStore(query: string): Promise<SearchItem[]>;
  SearchHubcap(query: string, limit: number): Promise<HubcapLibraryGame[]>;
  ExpandPackage(packageID: number): Promise<PackageInfo>;
  GetGameDetails(appID: number, language: string): Promise<GameDetails>;
  RefreshSteamCMDCatalog(appID: number): Promise<unknown[]>;
  BrowseLuaOrZipFile(): Promise<string>;
  BrowseLuaFolder(): Promise<string>;
  PreviewLuaImport(source: string, overrideAppID: number, lockOverride: number): Promise<LuaImportPreview>;
  AddGame(req: AddGameRequest): Promise<AddGameResult>;
  VerifyGame(appID: number): Promise<VerifyResult>;
  RepairGame(appID: number, ignoreBudget: boolean, metadataPriority: string): Promise<RepairResult>;
  PostInstallGame(appID: number): Promise<PostInstallResult>;
  RemoveGame(appID: number): Promise<void>;
  GenerateAchievements(appID: number, all: boolean, lang: string, force: boolean): Promise<AchievementGenerationResult[]>;
  OpenExternalURL(rawURL: string): Promise<void>;

  GetMetadataOverview(): Promise<MetadataOverview>;
  GetHubcapContents(appID: number): Promise<HubcapManifestContents>;
  CheckHubcapUpdates(): Promise<HubcapUpdate[]>;
  ApplyHubcapUpdates(appIDs: number[], ignoreBudget: boolean): Promise<HubcapApplyResult[]>;
  ExplainMetadata(appID: number): Promise<MetadataExplainResult>;
  RepairManifest(req: { app_id: number; depot_id: number; manifest_id?: string }): Promise<ManifestRepairResult>;
  RequestRyuu(kind: string, appID: number, branch: string): Promise<string>;

  GetCloudOverview(waitScan: boolean): Promise<CloudOverview>;
  ScanCloudApps(): Promise<unknown>;
  StartCloudOAuth(provider: string): Promise<CloudLoginResult>;
  CancelCloudOAuth(): Promise<void>;
  LogoutCloud(provider: string, all: boolean): Promise<CloudLogoutResult[]>;
  SetCloudStatsSync(enabled: boolean): Promise<void>;
  ExcludeFromCloud(appIDs: number[]): Promise<number>;
  ExcludeOwnedFromCloud(webToken: string): Promise<ExcludeOwnedResult>;
  PruneCloudFolders(accountID: string, dryRun: boolean, force: boolean): Promise<PruneReport>;
  SyncCloudApps(appIDs: number[], syncAll: boolean, accountID: string, force: boolean): Promise<CloudSyncResult[]>;
  PublishCloudApps(appIDs: number[], accountID: string): Promise<CloudPublishResult[]>;

  GetSystemOverview(): Promise<SystemOverview>;
  DiagnoseSystem(): Promise<DoctorReport>;
  InstallSystem(targetArch: string): Promise<void>;
  RepairSystem(): Promise<void>;
  CheckSystemUpdate(): Promise<UpdateCheckResult>;
  UpdateSystem(): Promise<void>;
  RestartApp(): Promise<void>;
  CreateSnapshot(): Promise<string>;
  RollbackSnapshot(): Promise<void>;
  PurgeSystem(): Promise<void>;
  LaunchSteam(relaunchIfUnhooked: boolean): Promise<number>;
  GetConfigSnapshot(): Promise<ConfigSnapshot>;
  SetConfigValue(key: string, value: string): Promise<void>;
  UnsetConfigValue(key: string): Promise<void>;
  StartLuaToolsOAuth(): Promise<string>;
  CancelLuaToolsOAuth(): Promise<void>;
  RedeemLuaToolsCode(code: string): Promise<void>;
  GetSupportBundle(logLines: number): Promise<SupportBundle>;
  SaveSupportReportDialog(): Promise<string>;
  CopyTextToClipboard(text: string): Promise<void>;
  GetCredits(): Promise<CreditsInfo>;
  ToggleFullscreen(): Promise<boolean>;
  IsFullscreen(): Promise<boolean>;
  ToggleMaximise(): Promise<boolean>;
  IsMaximised(): Promise<boolean>;
  GetHostEnvironment(): Promise<HostEnvironment>;
  OpenLocalFolder(target: string): Promise<void>;
}

interface WailsRuntime {
  EventsOn(eventName: string, callback: (...data: any[]) => void): () => void;
  OnFileDrop?(callback: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean): void;
  OnFileDropOff?(): void;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppBridge;
      };
    };
    runtime?: WailsRuntime;
  }
}

export function getApp(): WailsAppBridge {
  const bridge = window.go?.main?.App;
  if (!bridge) {
    throw new Error("Wails Go backend is unavailable (launch via stm-gui).");
  }
  return bridge;
}

export function onProgressEvent(handler: (payload: ProgressPayload) => void): () => void {
  const rt = window.runtime;
  if (!rt?.EventsOn) {
    return () => {};
  }
  return rt.EventsOn("progress:event", (payload: ProgressPayload) => {
    if (payload) {
      handler(payload);
    }
  });
}

export function onRuntimeEvent<T>(name: string, handler: (data: T) => void): () => void {
  const rt = window.runtime;
  if (!rt?.EventsOn) {
    return () => {};
  }
  return rt.EventsOn(name, (data: T) => handler(data));
}

export function onFileDrop(handler: (paths: string[]) => void): () => void {
  const rt = window.runtime;
  if (!rt?.OnFileDrop) {
    return () => {};
  }
  rt.OnFileDrop((_x, _y, paths) => {
    if (Array.isArray(paths) && paths.length > 0) {
      handler(paths);
    }
  }, false);
  return () => {
    rt.OnFileDropOff?.();
  };
}

export function steamHeaderUrl(appId: number): string {
  return `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appId}/header.jpg`;
}

export function steamCapsuleUrl(appId: number): string {
  return `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appId}/capsule_231x87.jpg`;
}

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(1)} ${units[idx]}`;
}
