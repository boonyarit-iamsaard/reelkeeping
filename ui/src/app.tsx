import {
  ArrowLeft,
  BookmarkPlus,
  Camera,
  EyeOff,
  FolderPlus,
  Lock,
  Pause,
  Play,
  RefreshCw,
  Repeat,
  Search,
  Shuffle,
  SkipBack,
  SkipForward,
  Star,
  Tag as TagIcon,
  Trash2,
  User,
  Volume2,
  VolumeX,
  X,
} from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import type { ItemDetail, ItemSummary, PlayerState, Volume } from "./api";
import { api, formatSize, formatTime } from "./api";
import iconUrl from "./icon.svg";
import { titlebarDoubleClick, WindowControls } from "./window-controls";

const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 2];
const DEFAULT_PIN = "1234";

interface MediaCardProps {
  item: ItemSummary;
  cacheBust: number;
  onOpen: (id: string) => void;
}

function MediaCard({ item, cacheBust, onOpen }: Readonly<MediaCardProps>) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  const hoverTimer = useRef<number | null>(null);
  const [scrubReady, setScrubReady] = useState(false);

  const handleEnter = () => {
    if (!item.hasStoryboard || !item.primaryFileId) {
      return;
    }
    hoverTimer.current = window.setTimeout(() => setScrubReady(true), 120);
  };

  const handleMove = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!scrubReady || !item.hasStoryboard) {
      return;
    }
    const rect = e.currentTarget.getBoundingClientRect();
    const ratio = Math.max(
      0,
      Math.min(0.999, (e.clientX - rect.left) / rect.width),
    );
    setHoverIdx(Math.floor(ratio * 25));
  };

  const handleLeave = () => {
    if (hoverTimer.current) {
      window.clearTimeout(hoverTimer.current);
      hoverTimer.current = null;
    }
    setScrubReady(false);
    setHoverIdx(null);
  };

  const col = hoverIdx !== null ? hoverIdx % 5 : 0;
  const row = hoverIdx !== null ? Math.floor(hoverIdx / 5) : 0;
  const coverUrl = item.hasCover
    ? `/media/cover/${item.id}?v=${cacheBust}`
    : "";
  const sbUrl = item.primaryFileId
    ? `/media/storyboard/${item.primaryFileId}?v=${cacheBust}`
    : "";

  let preview = (
    <div className="flex h-full w-full items-center justify-center text-xs text-zinc-600">
      {item.probeState === "failed" ? "Probe failed" : "Generating preview…"}
    </div>
  );
  if (hoverIdx !== null && scrubReady && sbUrl) {
    preview = (
      <div
        className="h-full w-full bg-no-repeat"
        style={{
          backgroundImage: `url(${sbUrl})`,
          backgroundSize: "500% 500%",
          backgroundPosition: `${(col / 4) * 100}% ${(row / 4) * 100}%`,
        }}
      />
    );
  } else if (coverUrl) {
    preview = (
      <img
        src={coverUrl}
        alt={item.title}
        className="h-full w-full object-cover"
        loading="lazy"
      />
    );
  }

  return (
    <button
      type="button"
      onClick={() => onOpen(item.id)}
      className="group flex flex-col overflow-hidden rounded-xl border border-zinc-800/80 bg-zinc-900/70 text-left transition hover:border-indigo-500/60 focus:ring-2 focus:ring-indigo-500 focus:outline-hidden"
    >
      {/* biome-ignore lint/a11y/noStaticElementInteractions: hover preview only; the card button is the control */}
      <div
        className="relative aspect-video w-full overflow-hidden bg-zinc-950"
        onMouseEnter={handleEnter}
        onMouseMove={handleMove}
        onMouseLeave={handleLeave}
      >
        {preview}

        {/* Scrub progress indicator */}
        {hoverIdx !== null && scrubReady && (
          <div className="absolute right-0 bottom-0 left-0 h-1 bg-black/50">
            <div
              className="h-full bg-indigo-400"
              style={{ width: `${((hoverIdx + 1) / 25) * 100}%` }}
            />
          </div>
        )}

        {/* Badges */}
        <div className="absolute top-2 left-2 flex items-center gap-1">
          {!item.online && (
            <span className="rounded bg-amber-500/90 px-1.5 py-0.5 text-[10px] font-semibold text-black">
              {item.locationState === "missing" ? "MISSING" : "OFFLINE"}
            </span>
          )}
          {item.volumeRole === "inbox" && (
            <span className="rounded bg-indigo-600/90 px-1.5 py-0.5 text-[10px] font-semibold text-white">
              INBOX
            </span>
          )}
          {item.hasCustomCover && (
            <span className="rounded bg-emerald-600/80 px-1.5 py-0.5 text-[10px] font-semibold text-white">
              CUSTOM
            </span>
          )}
        </div>

        <div className="absolute right-2 bottom-2 flex items-center gap-1">
          {item.durationMs > 0 && (
            <span className="rounded bg-black/75 px-1.5 py-0.5 font-mono text-[11px] text-zinc-100">
              {formatTime(item.durationMs)}
            </span>
          )}
        </div>
        {item.height > 0 && (
          <span className="absolute top-2 right-2 rounded bg-black/70 px-1.5 py-0.5 text-[10px] font-medium text-zinc-300 uppercase">
            {item.height}p · {item.videoCodec || item.container}
          </span>
        )}
      </div>

      <div className="flex flex-1 flex-col gap-1.5 p-2.5">
        <div
          className="line-clamp-1 text-sm font-medium text-zinc-100"
          title={item.title}
        >
          {item.title}
        </div>
        <div className="flex items-center justify-between text-[11px] text-zinc-400">
          <div className="flex items-center gap-0.5">
            {[1, 2, 3, 4, 5].map((n) => (
              <Star
                key={n}
                className={`h-3 w-3 ${
                  (item.rating ?? 0) >= n
                    ? "fill-amber-400 text-amber-400"
                    : "text-zinc-700"
                }`}
              />
            ))}
          </div>
          <span>
            {item.markerCount > 0 ? `${item.markerCount} marks · ` : ""}
            {formatSize(item.sizeBytes)}
          </span>
        </div>
        {item.tags.length > 0 && (
          <div className="mt-0.5 flex flex-wrap gap-1">
            {item.tags.slice(0, 3).map((t) => (
              <span
                key={t}
                className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-300"
              >
                {t}
              </span>
            ))}
            {item.tags.length > 3 && (
              <span className="text-[10px] text-zinc-500">
                +{item.tags.length - 3}
              </span>
            )}
          </div>
        )}
      </div>
    </button>
  );
}

interface PlayerControlsProps {
  item: ItemDetail;
  playerState: PlayerState;
  cacheBust: number;
  sendCmd: (action: string, value?: number) => void;
  onCaptureCover: () => void;
  onClearCover: () => void;
}

function PlayerControls({
  item,
  playerState,
  cacheBust,
  sendCmd,
  onCaptureCover,
  onClearCover,
}: Readonly<PlayerControlsProps>) {
  const [seekPreview, setSeekPreview] = useState<{
    ratio: number;
    idx: number;
  } | null>(null);
  const duration = playerState.durationMs || item.durationMs || 0;
  const pct =
    duration > 0 ? Math.min(100, (playerState.positionMs / duration) * 100) : 0;

  const volume = playerState.muted ? 0 : Math.round(playerState.volume);

  let loopLabel = "Loop";
  if (playerState.loopA !== null) {
    loopLabel = playerState.loopB === null ? "A…" : "A-B";
  }

  return (
    <div className="flex shrink-0 flex-col gap-2.5 border-t border-zinc-800/80 bg-zinc-950 px-4 pt-3 pb-8">
      {/* Seek bar; its preview opens downwards because the native video window covers anything above */}
      <div className="relative flex h-5 items-center rounded has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-indigo-500">
        <input
          type="range"
          aria-label="Seek"
          aria-valuetext={formatTime(playerState.positionMs)}
          min={0}
          max={duration}
          disabled={!duration}
          value={playerState.positionMs}
          onChange={(e) => sendCmd("seek-abs", Number(e.target.value))}
          onMouseMove={(e) => {
            const rect = e.currentTarget.getBoundingClientRect();
            const ratio = Math.max(
              0,
              Math.min(0.999, (e.clientX - rect.left) / rect.width),
            );
            setSeekPreview({ ratio, idx: Math.floor(ratio * 25) });
          }}
          onMouseLeave={() => setSeekPreview(null)}
          className="absolute inset-0 z-10 h-full w-full cursor-pointer appearance-none opacity-0 [&::-webkit-slider-thumb]:w-px [&::-webkit-slider-thumb]:appearance-none"
        />
        {seekPreview && item.hasStoryboard && item.primaryFileId && (
          <div
            className="pointer-events-none absolute top-4 z-10 -translate-x-1/2 overflow-hidden rounded-lg border border-zinc-600 bg-black shadow-xl"
            style={{
              left: `${Math.max(8, Math.min(92, seekPreview.ratio * 100))}%`,
              width: 128,
              height: 72,
            }}
          >
            <div
              className="h-full w-full bg-no-repeat"
              style={{
                backgroundImage: `url(/media/storyboard/${item.primaryFileId}?v=${cacheBust})`,
                backgroundSize: "500% 500%",
                backgroundPosition: `${((seekPreview.idx % 5) / 4) * 100}% ${(Math.floor(seekPreview.idx / 5) / 4) * 100}%`,
              }}
            />
            <div className="absolute right-1 bottom-0.5 rounded bg-black/80 px-1 font-mono text-[10px]">
              {formatTime(seekPreview.ratio * duration)}
            </div>
          </div>
        )}

        <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
          <div className="h-full bg-indigo-500" style={{ width: `${pct}%` }} />
        </div>

        {/* Marker ticks on seek bar */}
        {duration > 0 &&
          item.markers.map((m) => (
            <div
              key={m.id}
              title={`${m.title} (${formatTime(m.positionMs)})`}
              className="pointer-events-none absolute top-1/2 h-3.5 w-1.5 -translate-y-1/2 rounded-xs bg-amber-400"
              style={{
                left: `${Math.min(99, (m.positionMs / duration) * 100)}%`,
              }}
            />
          ))}
      </div>

      {/* Transport controls */}
      <div className="flex items-center gap-2 text-xs">
        <button
          type="button"
          onClick={() => sendCmd("seek-rel", -5000)}
          className="rounded-lg bg-zinc-900 p-1.5 text-zinc-200 hover:bg-zinc-800"
          title="-5s"
        >
          <SkipBack className="h-4 w-4" />
        </button>
        <button
          type="button"
          onClick={() => sendCmd("toggle-pause")}
          className="rounded-lg bg-indigo-600 p-2 text-white hover:bg-indigo-500"
          title="Play / Pause (Space)"
        >
          {playerState.paused ? (
            <Play className="h-4 w-4" />
          ) : (
            <Pause className="h-4 w-4" />
          )}
        </button>
        <button
          type="button"
          onClick={() => sendCmd("seek-rel", 5000)}
          className="rounded-lg bg-zinc-900 p-1.5 text-zinc-200 hover:bg-zinc-800"
          title="+5s"
        >
          <SkipForward className="h-4 w-4" />
        </button>

        <span className="ml-1 font-mono text-zinc-300">
          {formatTime(playerState.positionMs)} / {formatTime(duration)}
        </span>

        <button
          type="button"
          onClick={() => sendCmd("ab-loop")}
          className={`ml-2 flex items-center gap-1 rounded-md border px-2 py-1 ${
            playerState.loopA !== null
              ? "border-amber-500/60 bg-amber-500/20 text-amber-300"
              : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
          }`}
          title="Cycle A-B loop"
        >
          <Repeat className="h-3.5 w-3.5" />
          {loopLabel}
        </button>

        <select
          value={playerState.speed}
          onChange={(e) => {
            sendCmd("speed", Number.parseFloat(e.target.value));
            e.target.blur(); // give the arrow keys back to seek and volume
          }}
          className="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-xs text-zinc-200"
        >
          {SPEEDS.map((s) => (
            <option key={s} value={s}>
              {s}x
            </option>
          ))}
        </select>

        <div className="ml-auto flex items-center gap-2">
          <button
            type="button"
            onClick={onCaptureCover}
            className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-800"
            title="Save current frame as custom cover"
          >
            <Camera className="h-3.5 w-3.5" /> Set Cover
          </button>
          {item.hasCustomCover && (
            <button
              type="button"
              onClick={onClearCover}
              className="rounded-lg bg-zinc-900 p-1.5 text-zinc-200 hover:bg-zinc-800"
              aria-label="Remove custom cover"
              title="Remove custom cover and use the automatic one"
            >
              <X className="h-4 w-4" />
            </button>
          )}

          <button
            type="button"
            onClick={() => sendCmd("toggle-mute")}
            title="Mute (M), volume (↑ / ↓)"
            className="rounded-lg bg-zinc-900 p-1.5 text-zinc-200 hover:bg-zinc-800"
          >
            {playerState.muted ? (
              <VolumeX className="h-4 w-4" />
            ) : (
              <Volume2 className="h-4 w-4" />
            )}
          </button>
          <div className="group relative flex items-center">
            <input
              type="range"
              aria-label="Volume"
              aria-valuetext={`${volume}%`}
              min={0}
              max={100}
              value={volume}
              onChange={(e) => sendCmd("volume", Number(e.target.value))}
              className="w-20 accent-indigo-500"
            />
            {/* Opens downwards: the native video window covers anything above the controls */}
            <div className="pointer-events-none absolute top-full left-1/2 mt-1 hidden -translate-x-1/2 rounded border border-zinc-600 bg-zinc-800 px-1.5 py-0.5 font-mono text-[11px] text-zinc-100 group-hover:block group-active:block group-has-[:focus-visible]:block">
              {volume}%
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

interface LockScreenProps {
  onUnlock: () => void;
}

// Neutral Boss Key / Lock Screen
function LockScreen({ onUnlock }: Readonly<LockScreenProps>) {
  const [pinInput, setPinInput] = useState("");
  const [pinError, setPinError] = useState("");
  const pinRef = useRef<HTMLInputElement>(null);

  useEffect(() => pinRef.current?.focus(), []);

  const handleUnlock = (e: React.FormEvent) => {
    e.preventDefault();
    if (pinInput === DEFAULT_PIN) {
      onUnlock();
    } else {
      setPinError("Incorrect PIN (default: 1234)");
    }
  };

  return (
    <div className="flex h-screen w-screen items-center justify-center bg-zinc-950">
      {/* biome-ignore lint/a11y/noStaticElementInteractions: titlebar gesture; the maximize button is the accessible path */}
      <div
        className="titlebar absolute inset-x-0 top-0 flex h-10 justify-end"
        onDoubleClick={titlebarDoubleClick}
      >
        <WindowControls />
      </div>
      <form
        onSubmit={handleUnlock}
        className="flex w-80 flex-col gap-4 rounded-2xl border border-zinc-800 bg-zinc-900 p-6 shadow-2xl"
      >
        <div className="flex items-center gap-2 font-semibold text-zinc-200">
          <Lock className="h-5 w-5 text-zinc-400" />
          <span>Workspace Locked</span>
        </div>
        <p className="text-xs text-zinc-500">
          Playback paused and muted. Enter PIN to continue (default:{" "}
          <code>1234</code>).
        </p>
        <input
          type="password"
          ref={pinRef}
          value={pinInput}
          onChange={(e) => setPinInput(e.target.value)}
          placeholder="PIN"
          className="w-full rounded-lg border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
        />
        {pinError && <div className="text-xs text-red-400">{pinError}</div>}
        <button
          type="submit"
          className="w-full rounded-lg bg-indigo-600 py-2 text-sm font-medium text-white transition hover:bg-indigo-500"
        >
          Unlock
        </button>
      </form>
    </div>
  );
}

export function App() {
  const [volumes, setVolumes] = useState<Volume[]>([]);
  const [items, setItems] = useState<ItemSummary[]>([]);
  const [cacheBust, setCacheBust] = useState(1);
  const [query, setQuery] = useState("");
  const [roleFilter, setRoleFilter] = useState<string>("");
  const [minRating, setMinRating] = useState<number>(0);
  const [unwatchedOnly, setUnwatchedOnly] = useState(false);
  const [randomSeed, setRandomSeed] = useState(0);
  const [scanning, setScanning] = useState(false);

  // Player & inspector state
  const [activeItem, setActiveItem] = useState<ItemDetail | null>(null);
  const [playerState, setPlayerState] = useState<PlayerState>({
    playing: false,
    paused: true,
    positionMs: 0,
    durationMs: 0,
    volume: 100,
    muted: false,
    speed: 1,
    loopA: null,
    loopB: null,
    itemId: "",
    error: "",
  });
  const [newTag, setNewTag] = useState("");
  const [newPerformer, setNewPerformer] = useState("");
  const [newMarkerTitle, setNewMarkerTitle] = useState("");
  const [editTitle, setEditTitle] = useState("");
  const [editNotes, setEditNotes] = useState("");
  const [playerError, setPlayerError] = useState("");
  const [toast, setToast] = useState("");

  // Boss key / PIN lock
  const [locked, setLocked] = useState(false);

  const videoSlotRef = useRef<HTMLDivElement | null>(null);
  const volumeChangedAt = useRef(0);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => setToast(""), 2200);
  }, []);

  const refreshLibrary = useCallback(async () => {
    try {
      const [vols, list] = await Promise.all([
        api.listVolumes(),
        api.listItems({
          query,
          role: roleFilter,
          minRating,
          unwatched: unwatchedOnly,
          random: randomSeed > 0,
        }),
      ]);
      setVolumes(vols || []);
      setItems(list || []);
    } catch {
      // Backend may still be starting up
    }
  }, [query, roleFilter, minRating, unwatchedOnly, randomSeed]);

  useEffect(() => {
    const t = window.setTimeout(refreshLibrary, 120);
    return () => window.clearTimeout(t);
  }, [refreshLibrary]);

  // Subscribe to Wails backend events
  useEffect(() => {
    const off1 = api.onEvent("media:updated", () => {
      setCacheBust((c) => c + 1);
      void refreshLibrary();
    });
    const off2 = api.onEvent("library:changed", () => {
      void refreshLibrary();
    });
    const off3 = api.onEvent("player:state", (st) => {
      // A state sent just before a volume change would pull the slider back.
      const keepVolume = Date.now() - volumeChangedAt.current < 500;
      setPlayerState((s) =>
        keepVolume ? { ...st, volume: s.volume, muted: s.muted } : st,
      );
    });
    return () => {
      off1();
      off2();
      off3();
    };
  }, [refreshLibrary]);

  // Keep native mpv child HWND flush inside videoSlotRef
  const syncBounds = useCallback(() => {
    if (!activeItem || locked || playerError || !videoSlotRef.current) {
      api.playerHide().catch(() => {});
      return;
    }
    const rect = videoSlotRef.current.getBoundingClientRect();
    api
      .playerSetBounds({
        x: rect.left,
        y: rect.top,
        width: rect.width,
        height: rect.height,
        dpr: window.devicePixelRatio || 1,
      })
      .catch(() => {});
  }, [activeItem, locked, playerError]);

  useEffect(() => {
    syncBounds();
    const el = videoSlotRef.current;
    if (!el) {
      return;
    }
    const ro = new ResizeObserver(syncBounds);
    ro.observe(el);
    window.addEventListener("resize", syncBounds);
    return () => {
      ro.disconnect();
      window.removeEventListener("resize", syncBounds);
    };
  }, [syncBounds]);

  const triggerBossKey = useCallback(() => {
    setLocked(true);
    api.bossKeyActivate().catch(() => {});
  }, []);

  const sendCmd = useCallback(
    (action: string, value = 0) => {
      if (action === "volume" || action === "volume-rel") {
        volumeChangedAt.current = Date.now();
        setPlayerState((s) => ({
          ...s,
          volume:
            action === "volume"
              ? value
              : Math.max(0, Math.min(100, s.volume + value)),
          muted: s.muted && value <= 0,
        }));
      } else {
        volumeChangedAt.current = 0;
      }
      api.playerCommand(action, value).catch((err) => {
        const msg = err instanceof Error ? err.message : String(err);
        showToast(`Player error: ${msg}`);
      });
    },
    [showToast],
  );

  const closePlayer = useCallback(async () => {
    setPlayerError("");
    await api.playerStop().catch(() => {});
    setActiveItem(null);
    await refreshLibrary();
  }, [refreshLibrary]);

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.shiftKey && e.key.toLowerCase() === "h") {
        e.preventDefault();
        triggerBossKey();
        return;
      }
      if (locked) {
        return;
      }
      // The volume slider keeps focus after a click; shortcuts must still work then.
      if (
        e.target instanceof Element &&
        e.target.matches('input:not([type="range"]), textarea, select')
      ) {
        return;
      }
      if (!activeItem) {
        return;
      }

      if (e.code === "Space") {
        e.preventDefault();
        sendCmd("toggle-pause");
      } else if (e.code === "ArrowLeft") {
        e.preventDefault();
        sendCmd("seek-rel", -5000);
      } else if (e.code === "ArrowRight") {
        e.preventDefault();
        sendCmd("seek-rel", 5000);
      } else if (e.code === "ArrowUp" || e.code === "ArrowDown") {
        e.preventDefault();
        sendCmd("volume-rel", e.code === "ArrowUp" ? 5 : -5);
      } else if (e.key.toLowerCase() === "m") {
        sendCmd("toggle-mute");
      } else if (e.key === "Escape") {
        void closePlayer();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [activeItem, locked, triggerBossKey, sendCmd, closePlayer]);

  const openItem = async (id: string) => {
    setPlayerError("");
    setPlayerState((s) => ({
      ...s,
      positionMs: 0,
      durationMs: 0,
      loopA: null,
      loopB: null,
    }));
    const detail = await api.getItemDetail(id);
    setActiveItem(detail);
    setEditTitle(detail.title);
    setEditNotes(detail.notes);
    try {
      await api.playItem(id);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setPlayerError(msg);
      showToast(`Playback failed: ${msg}`);
    }
  };

  const reloadDetail = async (id: string) => {
    const d = await api.getItemDetail(id);
    // A save triggered by leaving the player must not reopen it.
    setActiveItem((cur) => (cur?.id === id ? d : cur));
    setEditTitle(d.title);
    setEditNotes(d.notes);
    await refreshLibrary();
  };

  const handleSaveMeta = async (ratingOverride?: number) => {
    if (!activeItem) {
      return;
    }
    if (
      ratingOverride === undefined &&
      editTitle === activeItem.title &&
      editNotes === activeItem.notes
    ) {
      return;
    }
    const r = ratingOverride ?? activeItem.rating ?? 0;
    await api.updateItemMeta({
      itemId: activeItem.id,
      title: editTitle || activeItem.title,
      rating: r,
      notes: editNotes,
    });
    await reloadDetail(activeItem.id);
    showToast("Saved metadata");
  };

  const handleRemoveMissing = async () => {
    if (
      !activeItem ||
      !window.confirm(
        `Remove "${activeItem.title}" from the library? Its tags, rating, notes, markers and cover will be deleted.`,
      )
    ) {
      return;
    }
    try {
      await api.removeMissingItem(activeItem.id);
    } catch (err) {
      showToast(`Could not remove: ${err}`);
      return;
    }
    await closePlayer();
    showToast("Removed from library");
  };

  const handleAddTag = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeItem || !newTag.trim()) {
      return;
    }
    await api.addTag(activeItem.id, newTag.trim());
    setNewTag("");
    await reloadDetail(activeItem.id);
  };

  const handleAddPerformer = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeItem || !newPerformer.trim()) {
      return;
    }
    await api.addPerformer(activeItem.id, newPerformer.trim());
    setNewPerformer("");
    await reloadDetail(activeItem.id);
  };

  const handleAddMarker = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeItem) {
      return;
    }
    const title =
      newMarkerTitle.trim() || `Mark @ ${formatTime(playerState.positionMs)}`;
    await api.addMarker({
      itemId: activeItem.id,
      title,
      positionMs: playerState.positionMs,
    });
    setNewMarkerTitle("");
    await reloadDetail(activeItem.id);
    showToast("Marker added");
  };

  const handleCaptureCover = async () => {
    if (!activeItem) {
      return;
    }
    try {
      await api.captureFrameCover(activeItem.id);
    } catch (err) {
      showToast(`Could not save cover: ${err}`);
      return;
    }
    setCacheBust((c) => c + 1);
    await reloadDetail(activeItem.id);
    showToast("Saved current frame as custom cover");
  };

  const handleClearCover = async () => {
    if (!activeItem) {
      return;
    }
    try {
      await api.clearCustomCover(activeItem.id);
    } catch (err) {
      showToast(`Could not remove cover: ${err}`);
      return;
    }
    setCacheBust((c) => c + 1);
    await reloadDetail(activeItem.id);
    showToast("Removed custom cover");
  };

  if (locked) {
    return <LockScreen onUnlock={() => setLocked(false)} />;
  }

  return (
    <div className="flex h-screen w-screen flex-col overflow-hidden bg-[#0a0b0e] text-zinc-100">
      {/* Top Bar */}
      {/* biome-ignore lint/a11y/noStaticElementInteractions: titlebar gesture; the maximize button is the accessible path */}
      <header
        className="titlebar flex h-14 shrink-0 items-center gap-3 border-b border-zinc-800/80 bg-zinc-950/90 pl-4 whitespace-nowrap"
        onDoubleClick={titlebarDoubleClick}
      >
        {activeItem ? (
          <button
            type="button"
            onClick={closePlayer}
            className="flex items-center gap-1.5 rounded-lg bg-zinc-800 px-2.5 py-1.5 text-sm text-zinc-200 transition hover:bg-zinc-700"
          >
            <ArrowLeft className="h-4 w-4" />
            Library
          </button>
        ) : (
          <div className="hidden items-center gap-2 pr-2 text-sm font-semibold tracking-tight text-zinc-200 lg:flex">
            <img src={iconUrl} alt="" className="h-6 w-6" />
            <span>Reelkeeping</span>
          </div>
        )}

        {!activeItem && (
          <>
            <div className="relative max-w-md min-w-0 flex-1">
              <Search className="absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-zinc-500" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search Thai or English titles…"
                className="w-full rounded-lg border border-zinc-800 bg-zinc-900 py-1.5 pr-3 pl-9 text-sm text-zinc-100 placeholder:text-zinc-500 focus:border-indigo-500 focus:outline-hidden"
              />
            </div>

            <div className="flex items-center gap-1">
              {["", "inbox", "library", "archive"].map((r) => (
                <button
                  type="button"
                  key={r || "all"}
                  onClick={() => setRoleFilter(r)}
                  className={`rounded-md px-2.5 py-1 text-xs font-medium capitalize transition ${
                    roleFilter === r
                      ? "bg-indigo-600 text-white"
                      : "border border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
                  }`}
                >
                  {r || "All"}
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={() => setMinRating((r) => (r === 4 ? 0 : 4))}
              className={`flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs transition ${
                minRating >= 4
                  ? "border-amber-500/60 bg-amber-500/20 text-amber-300"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
              }`}
              title="4+ stars"
            >
              <Star className="h-3.5 w-3.5" /> 4+
            </button>

            <button
              type="button"
              onClick={() => setUnwatchedOnly((u) => !u)}
              className={`rounded-md border px-2.5 py-1 text-xs transition ${
                unwatchedOnly
                  ? "border-emerald-500/60 bg-emerald-500/20 text-emerald-300"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
              }`}
            >
              Unwatched
            </button>

            <button
              type="button"
              onClick={() => setRandomSeed((s) => (s === 0 ? Date.now() : 0))}
              className={`rounded-md border p-1.5 transition ${
                randomSeed > 0
                  ? "border-indigo-500/60 bg-indigo-500/20 text-indigo-300"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400 hover:text-zinc-200"
              }`}
              title="Shuffle"
            >
              <Shuffle className="h-4 w-4" />
            </button>
          </>
        )}

        <div className="ml-auto flex items-center gap-2">
          {!activeItem && (
            <>
              <button
                type="button"
                onClick={async () => {
                  try {
                    const res = await api.addVolumeWithDialog("library");
                    if (res?.state === "aborted") {
                      showToast(res.message);
                    }
                  } catch (err) {
                    showToast(`Could not add folder: ${err}`);
                  }
                  await refreshLibrary();
                }}
                title="Add Folder"
                className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-200 transition hover:bg-zinc-800"
              >
                <FolderPlus className="h-3.5 w-3.5" />{" "}
                <span className="hidden xl:inline">Add Folder</span>
              </button>
              <button
                type="button"
                onClick={async () => {
                  setScanning(true);
                  const results = await api.rescanAll();
                  await refreshLibrary();
                  setScanning(false);
                  const aborted = results?.find((r) => r.state === "aborted");
                  showToast(
                    aborted
                      ? `Scan incomplete: ${aborted.message}`
                      : "Scan complete",
                  );
                }}
                title="Rescan"
                className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-200 transition hover:bg-zinc-800"
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${scanning ? "animate-spin" : ""}`}
                />
                <span className="hidden xl:inline">Rescan</span>
              </button>
            </>
          )}
          <button
            type="button"
            onClick={triggerBossKey}
            className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-red-700/60 hover:bg-red-950/70 hover:text-red-200"
            title="Boss Key (Ctrl+Shift+H)"
          >
            <EyeOff className="h-3.5 w-3.5" />
            Hide
          </button>
        </div>
        <WindowControls />
      </header>

      {/* Main Content */}
      {!activeItem ? (
        <main className="flex-1 overflow-y-auto p-4">
          {volumes.length > 0 && (
            <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-zinc-400">
              {volumes.map((v) => (
                <span
                  key={v.id}
                  className="flex items-center gap-1.5 rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1"
                >
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${v.online ? "bg-emerald-400" : "bg-amber-400"}`}
                  />
                  <span className="text-zinc-200">{v.label}</span>
                  <span className="text-[10px] text-zinc-500 uppercase">
                    {v.role}
                  </span>
                  <span className="text-zinc-500">({v.itemCount})</span>
                </span>
              ))}
            </div>
          )}

          {items.length === 0 ? (
            <div className="flex h-[60vh] flex-col items-center justify-center gap-2 text-zinc-500">
              <div className="text-sm">No videos match the current filter.</div>
              <div className="text-xs">
                Add a folder or drop MP4 / MKV / TS / WebM files into
                sample-media.
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              {items.map((item) => (
                <MediaCard
                  key={item.id}
                  item={item}
                  cacheBust={cacheBust}
                  onOpen={openItem}
                />
              ))}
            </div>
          )}
        </main>
      ) : (
        /* Docked Player + Right Inspector (Zero WebView overlap over native mpv HWND) */
        <div className="flex flex-1 overflow-hidden">
          <div className="flex min-w-0 flex-1 flex-col bg-black">
            {/* Native mpv popup window tracks this black container; the left gap keeps the window edge grabbable */}
            <div
              ref={videoSlotRef}
              className="relative ml-1.5 flex min-h-[240px] flex-1 items-center justify-center bg-black"
            >
              {playerError && (
                <div className="max-w-md rounded-lg border border-red-700/60 bg-red-950/70 px-4 py-3 text-center text-xs text-red-200">
                  <div className="mb-1 font-semibold">
                    Could not play this video
                  </div>
                  <div className="break-words text-red-300/90">
                    {playerError}
                  </div>
                  {activeItem.locationState === "missing" && (
                    <button
                      type="button"
                      onClick={handleRemoveMissing}
                      className="mt-3 inline-flex items-center gap-1.5 rounded-lg bg-red-800 px-2.5 py-1.5 text-white hover:bg-red-700"
                    >
                      <Trash2 className="h-3.5 w-3.5" /> Remove from library
                    </button>
                  )}
                </div>
              )}
            </div>

            <PlayerControls
              item={activeItem}
              playerState={playerState}
              cacheBust={cacheBust}
              sendCmd={sendCmd}
              onCaptureCover={handleCaptureCover}
              onClearCover={handleClearCover}
            />
          </div>

          {/* Right Docked Inspector Drawer */}
          <aside className="flex w-80 shrink-0 flex-col gap-5 overflow-y-auto border-l border-zinc-800/80 bg-zinc-950/95 p-4 text-xs">
            <div className="flex flex-col gap-2">
              <label
                htmlFor="edit-title"
                className="text-[11px] font-semibold tracking-wider text-zinc-500 uppercase"
              >
                Title
              </label>
              <input
                id="edit-title"
                value={editTitle}
                onChange={(e) => setEditTitle(e.target.value)}
                onBlur={() => handleSaveMeta()}
                className="w-full rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-sm text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
              />
              <div className="flex items-center gap-1 pt-1">
                {[1, 2, 3, 4, 5].map((n) => (
                  <button
                    type="button"
                    key={n}
                    onClick={() =>
                      handleSaveMeta(activeItem.rating === n ? 0 : n)
                    }
                    className="p-0.5"
                  >
                    <Star
                      className={`h-5 w-5 ${
                        (activeItem.rating ?? 0) >= n
                          ? "fill-amber-400 text-amber-400"
                          : "text-zinc-700 hover:text-zinc-500"
                      }`}
                    />
                  </button>
                ))}
              </div>
            </div>

            {/* Technical info */}
            <div className="flex flex-col gap-1 rounded-lg border border-zinc-800/80 bg-zinc-900/70 p-2.5 text-[11px] text-zinc-400">
              <div>
                <span className="text-zinc-500">Format:</span>{" "}
                {activeItem.container} · {activeItem.videoCodec} /{" "}
                {activeItem.audioCodec}
              </div>
              <div>
                <span className="text-zinc-500">Resolution:</span>{" "}
                {activeItem.width}×{activeItem.height} ·{" "}
                {formatSize(activeItem.sizeBytes)}
              </div>
              <div className="truncate" title={activeItem.relativePath}>
                <span className="text-zinc-500">File:</span>{" "}
                {activeItem.relativePath}
              </div>
            </div>

            {/* Tags */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                <TagIcon className="h-3.5 w-3.5" /> Tags
              </div>
              <div className="flex flex-wrap gap-1.5">
                {activeItem.tags.map((t) => (
                  <span
                    key={t}
                    className="inline-flex items-center gap-1 rounded-full border border-indigo-500/40 bg-indigo-500/20 px-2 py-0.5 text-indigo-200"
                  >
                    {t}
                    <button
                      type="button"
                      onClick={async () => {
                        await api.removeTag(activeItem.id, t);
                        await reloadDetail(activeItem.id);
                      }}
                    >
                      <X className="h-3 w-3 hover:text-white" />
                    </button>
                  </span>
                ))}
              </div>
              <form onSubmit={handleAddTag} className="flex gap-1.5">
                <input
                  value={newTag}
                  onChange={(e) => setNewTag(e.target.value)}
                  placeholder="Add tag…"
                  className="flex-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
                />
                <button
                  type="submit"
                  className="rounded-lg bg-zinc-800 px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-700"
                >
                  Add
                </button>
              </form>
            </div>

            {/* Performers */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                <User className="h-3.5 w-3.5" /> Performers
              </div>
              <div className="flex flex-wrap gap-1.5">
                {activeItem.performers.map((p) => (
                  <span
                    key={p}
                    className="inline-flex items-center gap-1 rounded-full border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-zinc-200"
                  >
                    {p}
                    <button
                      type="button"
                      onClick={async () => {
                        await api.removePerformer(activeItem.id, p);
                        await reloadDetail(activeItem.id);
                      }}
                    >
                      <X className="h-3 w-3 hover:text-white" />
                    </button>
                  </span>
                ))}
              </div>
              <form onSubmit={handleAddPerformer} className="flex gap-1.5">
                <input
                  value={newPerformer}
                  onChange={(e) => setNewPerformer(e.target.value)}
                  placeholder="Add performer…"
                  className="flex-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
                />
                <button
                  type="submit"
                  className="rounded-lg bg-zinc-800 px-2.5 py-1.5 text-zinc-200 hover:bg-zinc-700"
                >
                  Add
                </button>
              </form>
            </div>

            {/* Scene Markers */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] font-semibold tracking-wider text-zinc-500 uppercase">
                <BookmarkPlus className="h-3.5 w-3.5" /> Scene Markers
              </div>
              <form onSubmit={handleAddMarker} className="flex gap-1.5">
                <input
                  value={newMarkerTitle}
                  onChange={(e) => setNewMarkerTitle(e.target.value)}
                  placeholder={`Mark @ ${formatTime(playerState.positionMs)}`}
                  className="flex-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
                />
                <button
                  type="submit"
                  className="rounded-lg border border-amber-500/50 bg-amber-500/20 px-2.5 py-1.5 text-amber-200 hover:bg-amber-500/30"
                >
                  + Mark
                </button>
              </form>
              <div className="flex flex-col gap-1">
                {activeItem.markers.map((m) => (
                  <div
                    key={m.id}
                    className="flex items-center justify-between rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1.5 hover:border-amber-500/40"
                  >
                    <button
                      type="button"
                      onClick={() =>
                        api.playerCommand("seek-abs", m.positionMs)
                      }
                      className="flex min-w-0 flex-1 items-center gap-2 text-left"
                    >
                      <span className="shrink-0 font-mono text-amber-300">
                        {formatTime(m.positionMs)}
                      </span>
                      <span className="truncate text-zinc-200">{m.title}</span>
                    </button>
                    <button
                      type="button"
                      onClick={async () => {
                        await api.deleteMarker(m.id);
                        await reloadDetail(activeItem.id);
                      }}
                      className="pl-2 text-zinc-600 hover:text-red-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                ))}
              </div>
            </div>

            {/* Notes */}
            <div className="flex flex-col gap-2">
              <label
                htmlFor="edit-notes"
                className="text-[11px] font-semibold tracking-wider text-zinc-500 uppercase"
              >
                Notes
              </label>
              <textarea
                id="edit-notes"
                rows={4}
                value={editNotes}
                onChange={(e) => setEditNotes(e.target.value)}
                onBlur={() => handleSaveMeta()}
                placeholder="Notes…"
                className="w-full resize-none rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-100 focus:border-indigo-500 focus:outline-hidden"
              />
            </div>
          </aside>
        </div>
      )}

      {toast && (
        <div className="fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-full border border-zinc-700 bg-zinc-800 px-4 py-2 text-xs text-zinc-100 shadow-lg">
          {toast}
        </div>
      )}
    </div>
  );
}
