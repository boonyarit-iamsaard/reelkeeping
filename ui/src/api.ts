export interface Volume {
  id: string;
  label: string;
  kind: string;
  role: "inbox" | "library" | "archive";
  mountPath: string;
  lastSeenAt: number | null;
  online: boolean;
  itemCount: number;
}

export interface Tag {
  id: string;
  name: string;
}

export interface Performer {
  id: string;
  name: string;
  aliases: string;
  notes: string;
}

export interface Marker {
  id: string;
  itemId: string;
  title: string;
  positionMs: number;
  endMs: number | null;
  primaryTagId: string | null;
  createdAt: number;
}

export interface ItemSummary {
  id: string;
  title: string;
  rating: number | null;
  primaryFileId: string | null;
  container: string;
  videoCodec: string;
  audioCodec: string;
  width: number;
  height: number;
  durationMs: number;
  sizeBytes: number;
  probeState: string;
  volumeId: string;
  volumeLabel: string;
  volumeRole: string;
  relativePath: string;
  locationState: string;
  online: boolean;
  positionMs: number;
  playCount: number;
  hasCover: boolean;
  hasCustomCover: boolean;
  hasStoryboard: boolean;
  tags: string[];
  performers: string[];
  markerCount: number;
  createdAt: number;
  updatedAt: number;
}

export interface ItemDetail extends ItemSummary {
  notes: string;
  tagObjects: Tag[];
  performerObjects: Performer[];
  markers: Marker[];
  fullPath: string;
}

export interface ListFilter {
  query?: string;
  volumeId?: string;
  role?: string;
  tag?: string;
  performer?: string;
  minRating?: number;
  unwatched?: boolean;
  random?: boolean;
  limit?: number;
}

export interface ScanResult {
  state: string;
  message: string;
}

export interface PlayerState {
  playing: boolean;
  paused: boolean;
  positionMs: number;
  durationMs: number;
  volume: number;
  muted: boolean;
  speed: number;
  loopA: number | null;
  loopB: number | null;
  itemId: string;
  error: string;
}

interface BackendEvents {
  "media:updated": [id: string];
  "library:changed": [];
  "player:state": [state: PlayerState];
}

interface ItemMetaUpdate {
  itemId: string;
  title: string;
  rating: number;
  notes: string;
}

interface NewMarker {
  itemId: string;
  title: string;
  positionMs: number;
}

interface PlayerBounds {
  x: number;
  y: number;
  width: number;
  height: number;
  dpr: number;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: {
          GetToolStatus: () => Promise<Record<string, string>>;
          ListVolumes: () => Promise<Volume[]>;
          AddVolumeWithDialog: (role: string) => Promise<ScanResult | null>;
          RescanAll: () => Promise<ScanResult[] | null>;
          ListItems: (filter: ListFilter) => Promise<ItemSummary[]>;
          GetItemDetail: (itemId: string) => Promise<ItemDetail>;
          ListTags: () => Promise<Tag[]>;
          ListPerformers: () => Promise<Performer[]>;
          UpdateItemMeta: (
            itemId: string,
            title: string,
            rating: number,
            notes: string,
          ) => Promise<void>;
          RemoveMissingItem: (itemId: string) => Promise<void>;
          AddTag: (itemId: string, tagName: string) => Promise<void>;
          RemoveTag: (itemId: string, tagName: string) => Promise<void>;
          AddPerformer: (itemId: string, name: string) => Promise<void>;
          RemovePerformer: (itemId: string, name: string) => Promise<void>;
          AddMarker: (
            itemId: string,
            title: string,
            positionMs: number,
          ) => Promise<Marker>;
          DeleteMarker: (markerId: string) => Promise<void>;
          PlayItem: (itemId: string) => Promise<void>;
          PlayerSetBounds: (
            x: number,
            y: number,
            w: number,
            h: number,
            dpr: number,
          ) => Promise<void>;
          PlayerHide: () => Promise<void>;
          PlayerStop: () => Promise<void>;
          PlayerCommand: (action: string, value: number) => Promise<void>;
          CaptureFrameCover: (itemId: string) => Promise<void>;
          ClearCustomCover: (itemId: string) => Promise<void>;
          BossKeyActivate: () => Promise<void>;
        };
      };
    };
    runtime?: {
      EventsOn: <Name extends keyof BackendEvents>(
        eventName: Name,
        callback: (...data: BackendEvents[Name]) => void,
      ) => () => void;
      WindowMinimise: () => void;
      WindowToggleMaximise: () => void;
      WindowIsMaximised: () => Promise<boolean>;
      Quit: () => void;
    };
    wails?: {
      flags: { enableResize: boolean; resizeEdge?: string | undefined };
    };
  }
}

function app() {
  const a = window.go?.main?.App;
  if (!a) {
    throw new Error("Wails backend not ready");
  }
  return a;
}

export const api = {
  getToolStatus: () => app().GetToolStatus(),
  listVolumes: () => app().ListVolumes(),
  addVolumeWithDialog: (role: string) => app().AddVolumeWithDialog(role),
  rescanAll: () => app().RescanAll(),
  listItems: (filter: ListFilter) => app().ListItems(filter),
  getItemDetail: (itemId: string) => app().GetItemDetail(itemId),
  listTags: () => app().ListTags(),
  listPerformers: () => app().ListPerformers(),
  updateItemMeta: ({
    itemId,
    title,
    rating,
    notes,
  }: Readonly<ItemMetaUpdate>) =>
    app().UpdateItemMeta(itemId, title, rating, notes),
  removeMissingItem: (itemId: string) => app().RemoveMissingItem(itemId),
  addTag: (itemId: string, tagName: string) => app().AddTag(itemId, tagName),
  removeTag: (itemId: string, tagName: string) =>
    app().RemoveTag(itemId, tagName),
  addPerformer: (itemId: string, name: string) =>
    app().AddPerformer(itemId, name),
  removePerformer: (itemId: string, name: string) =>
    app().RemovePerformer(itemId, name),
  addMarker: ({ itemId, title, positionMs }: Readonly<NewMarker>) =>
    app().AddMarker(itemId, title, positionMs),
  deleteMarker: (markerId: string) => app().DeleteMarker(markerId),
  playItem: (itemId: string) => app().PlayItem(itemId),
  playerSetBounds: ({ x, y, width, height, dpr }: Readonly<PlayerBounds>) =>
    app().PlayerSetBounds(x, y, width, height, dpr),
  playerHide: () => app().PlayerHide(),
  playerStop: () => app().PlayerStop(),
  playerCommand: (action: string, value = 0) =>
    app().PlayerCommand(action, value),
  captureFrameCover: (itemId: string) => app().CaptureFrameCover(itemId),
  clearCustomCover: (itemId: string) => app().ClearCustomCover(itemId),
  bossKeyActivate: () => app().BossKeyActivate(),
  onEvent: <Name extends keyof BackendEvents>(
    name: Name,
    cb: (...data: BackendEvents[Name]) => void,
  ) => {
    if (!window.runtime?.EventsOn) {
      return () => {};
    }
    return window.runtime.EventsOn(name, cb);
  },
};

export function formatTime(ms: number): string {
  if (!ms || ms < 0) {
    return "0:00";
  }
  const totalSec = Math.floor(ms / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  }
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function formatSize(bytes: number): string {
  if (!bytes) {
    return "";
  }
  const mb = bytes / (1024 * 1024);
  if (mb >= 1024) {
    return `${(mb / 1024).toFixed(1)} GB`;
  }
  return `${mb.toFixed(1)} MB`;
}
