import { useCallback, useEffect, useRef, useState } from 'react'
import {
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
  Star,
  Tag as TagIcon,
  User,
  Volume2,
  VolumeX,
  X,
  ArrowLeft,
  SkipBack,
  SkipForward,
  Trash2,
} from 'lucide-react'
import {
  api,
  formatSize,
  formatTime,
  type ItemDetail,
  type ItemSummary,
  type PlayerState,
  type Volume,
} from './api'
import iconUrl from './icon.svg'
import { WindowControls, titlebarDoubleClick } from './WindowControls'

const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 2]
const DEFAULT_PIN = '1234'

function MediaCard({
  item,
  cacheBust,
  onOpen,
}: Readonly<{
  item: ItemSummary
  cacheBust: number
  onOpen: (id: string) => void
}>) {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null)
  const hoverTimer = useRef<number | null>(null)
  const [scrubReady, setScrubReady] = useState(false)

  const handleEnter = () => {
    if (!item.hasStoryboard || !item.primaryFileId) return
    hoverTimer.current = window.setTimeout(() => setScrubReady(true), 120)
  }

  const handleMove = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!scrubReady || !item.hasStoryboard) return
    const rect = e.currentTarget.getBoundingClientRect()
    const ratio = Math.max(0, Math.min(0.999, (e.clientX - rect.left) / rect.width))
    setHoverIdx(Math.floor(ratio * 25))
  }

  const handleLeave = () => {
    if (hoverTimer.current) {
      window.clearTimeout(hoverTimer.current)
      hoverTimer.current = null
    }
    setScrubReady(false)
    setHoverIdx(null)
  }

  const col = hoverIdx !== null ? hoverIdx % 5 : 0
  const row = hoverIdx !== null ? Math.floor(hoverIdx / 5) : 0
  const coverUrl = item.hasCover ? `/media/cover/${item.id}?v=${cacheBust}` : ''
  const sbUrl = item.primaryFileId ? `/media/storyboard/${item.primaryFileId}?v=${cacheBust}` : ''

  let preview = (
    <div className="w-full h-full flex items-center justify-center text-xs text-zinc-600">
      {item.probeState === 'failed' ? 'Probe failed' : 'Generating preview…'}
    </div>
  )
  if (hoverIdx !== null && scrubReady && sbUrl) {
    preview = (
      <div
        className="w-full h-full bg-no-repeat"
        style={{
          backgroundImage: `url(${sbUrl})`,
          backgroundSize: '500% 500%',
          backgroundPosition: `${(col / 4) * 100}% ${(row / 4) * 100}%`,
        }}
      />
    )
  } else if (coverUrl) {
    preview = <img src={coverUrl} alt={item.title} className="w-full h-full object-cover" loading="lazy" />
  }

  return (
    <button
      onClick={() => onOpen(item.id)}
      className="group text-left rounded-xl overflow-hidden bg-zinc-900/70 border border-zinc-800/80 hover:border-indigo-500/60 transition flex flex-col focus:outline-none focus:ring-2 focus:ring-indigo-500"
    >
      <div
        className="relative aspect-video w-full bg-zinc-950 overflow-hidden"
        onMouseEnter={handleEnter}
        onMouseMove={handleMove}
        onMouseLeave={handleLeave}
      >
        {preview}

        {/* Scrub progress indicator */}
        {hoverIdx !== null && scrubReady && (
          <div className="absolute bottom-0 left-0 right-0 h-1 bg-black/50">
            <div
              className="h-full bg-indigo-400"
              style={{ width: `${((hoverIdx + 1) / 25) * 100}%` }}
            />
          </div>
        )}

        {/* Badges */}
        <div className="absolute top-2 left-2 flex items-center gap-1">
          {!item.online && (
            <span className="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-amber-500/90 text-black">
              OFFLINE
            </span>
          )}
          {item.volumeRole === 'inbox' && (
            <span className="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-indigo-600/90 text-white">
              INBOX
            </span>
          )}
          {item.hasCustomCover && (
            <span className="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-emerald-600/80 text-white">
              CUSTOM
            </span>
          )}
        </div>

        <div className="absolute bottom-2 right-2 flex items-center gap-1">
          {item.durationMs > 0 && (
            <span className="px-1.5 py-0.5 rounded bg-black/75 text-[11px] font-mono text-zinc-100">
              {formatTime(item.durationMs)}
            </span>
          )}
        </div>
        {item.height > 0 && (
          <span className="absolute top-2 right-2 px-1.5 py-0.5 rounded bg-black/70 text-[10px] font-medium text-zinc-300 uppercase">
            {item.height}p · {item.videoCodec || item.container}
          </span>
        )}
      </div>

      <div className="p-2.5 flex flex-col gap-1.5 flex-1">
        <div className="text-sm font-medium text-zinc-100 line-clamp-1" title={item.title}>
          {item.title}
        </div>
        <div className="flex items-center justify-between text-[11px] text-zinc-400">
          <div className="flex items-center gap-0.5">
            {[1, 2, 3, 4, 5].map((n) => (
              <Star
                key={n}
                className={`w-3 h-3 ${
                  (item.rating ?? 0) >= n ? 'fill-amber-400 text-amber-400' : 'text-zinc-700'
                }`}
              />
            ))}
          </div>
          <span>
            {item.markerCount > 0 ? `${item.markerCount} marks · ` : ''}
            {formatSize(item.sizeBytes)}
          </span>
        </div>
        {item.tags.length > 0 && (
          <div className="flex flex-wrap gap-1 mt-0.5">
            {item.tags.slice(0, 3).map((t) => (
              <span
                key={t}
                className="px-1.5 py-0.5 rounded bg-zinc-800 text-[10px] text-zinc-300"
              >
                {t}
              </span>
            ))}
            {item.tags.length > 3 && (
              <span className="text-[10px] text-zinc-500">+{item.tags.length - 3}</span>
            )}
          </div>
        )}
      </div>
    </button>
  )
}

function PlayerControls({
  item,
  playerState,
  cacheBust,
  sendCmd,
  onCaptureCover,
}: Readonly<{
  item: ItemDetail
  playerState: PlayerState
  cacheBust: number
  sendCmd: (action: string, value?: number) => void
  onCaptureCover: () => void
}>) {
  const [seekPreview, setSeekPreview] = useState<{ ratio: number; idx: number } | null>(null)
  const duration = playerState.durationMs || item.durationMs || 0
  const pct = duration > 0 ? Math.min(100, (playerState.positionMs / duration) * 100) : 0

  let loopLabel = 'Loop'
  if (playerState.loopA !== null) loopLabel = playerState.loopB === null ? 'A…' : 'A-B'

  return (
    <div className="shrink-0 bg-zinc-950 border-t border-zinc-800/80 px-4 pt-3 pb-8 flex flex-col gap-2.5">
      {/* Seek bar; its preview opens downwards because the native video window covers anything above */}
      <div className="relative h-5 flex items-center rounded has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-indigo-500">
        <input
          type="range"
          aria-label="Seek"
          aria-valuetext={formatTime(playerState.positionMs)}
          min={0}
          max={duration}
          disabled={!duration}
          value={playerState.positionMs}
          onChange={(e) => sendCmd('seek-abs', Number(e.target.value))}
          onMouseMove={(e) => {
            const rect = e.currentTarget.getBoundingClientRect()
            const ratio = Math.max(0, Math.min(0.999, (e.clientX - rect.left) / rect.width))
            setSeekPreview({ ratio, idx: Math.floor(ratio * 25) })
          }}
          onMouseLeave={() => setSeekPreview(null)}
          className="absolute inset-0 z-10 w-full h-full opacity-0 cursor-pointer appearance-none [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:w-px"
        />
        {seekPreview && item.hasStoryboard && item.primaryFileId && (
          <div
            className="absolute top-4 -translate-x-1/2 rounded-lg overflow-hidden border border-zinc-600 shadow-xl pointer-events-none bg-black z-10"
            style={{
              left: `${Math.max(8, Math.min(92, seekPreview.ratio * 100))}%`,
              width: 128,
              height: 72,
            }}
          >
            <div
              className="w-full h-full bg-no-repeat"
              style={{
                backgroundImage: `url(/media/storyboard/${item.primaryFileId}?v=${cacheBust})`,
                backgroundSize: '500% 500%',
                backgroundPosition: `${((seekPreview.idx % 5) / 4) * 100}% ${(Math.floor(seekPreview.idx / 5) / 4) * 100}%`,
              }}
            />
            <div className="absolute bottom-0.5 right-1 px-1 rounded bg-black/80 text-[10px] font-mono">
              {formatTime(seekPreview.ratio * duration)}
            </div>
          </div>
        )}

        <div className="w-full h-1.5 rounded-full bg-zinc-800 relative overflow-hidden">
          <div className="h-full bg-indigo-500" style={{ width: `${pct}%` }} />
        </div>

        {/* Marker ticks on seek bar */}
        {duration > 0 &&
          item.markers.map((m) => (
            <div
              key={m.id}
              title={`${m.title} (${formatTime(m.positionMs)})`}
              className="absolute top-1/2 -translate-y-1/2 w-1.5 h-3.5 rounded-sm bg-amber-400 pointer-events-none"
              style={{ left: `${Math.min(99, (m.positionMs / duration) * 100)}%` }}
            />
          ))}
      </div>

      {/* Transport controls */}
      <div className="flex items-center gap-2 text-xs">
        <button
          onClick={() => sendCmd('seek-rel', -5000)}
          className="p-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 text-zinc-200"
          title="-5s"
        >
          <SkipBack className="w-4 h-4" />
        </button>
        <button
          onClick={() => sendCmd('toggle-pause')}
          className="p-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white"
          title="Play / Pause (Space)"
        >
          {playerState.paused ? <Play className="w-4 h-4" /> : <Pause className="w-4 h-4" />}
        </button>
        <button
          onClick={() => sendCmd('seek-rel', 5000)}
          className="p-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 text-zinc-200"
          title="+5s"
        >
          <SkipForward className="w-4 h-4" />
        </button>

        <span className="font-mono text-zinc-300 ml-1">
          {formatTime(playerState.positionMs)} / {formatTime(duration)}
        </span>

        <button
          onClick={() => sendCmd('ab-loop')}
          className={`ml-2 px-2 py-1 rounded-md border flex items-center gap-1 ${
            playerState.loopA !== null
              ? 'bg-amber-500/20 border-amber-500/60 text-amber-300'
              : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200'
          }`}
          title="Cycle A-B loop"
        >
          <Repeat className="w-3.5 h-3.5" />
          {loopLabel}
        </button>

        <select
          value={playerState.speed}
          onChange={(e) => {
            sendCmd('speed', Number.parseFloat(e.target.value))
            e.target.blur() // give the arrow keys back to seek and volume
          }}
          className="px-2 py-1 rounded-md bg-zinc-900 border border-zinc-800 text-zinc-200 text-xs"
        >
          {SPEEDS.map((s) => (
            <option key={s} value={s}>
              {s}x
            </option>
          ))}
        </select>

        <div className="ml-auto flex items-center gap-2">
          <button
            onClick={onCaptureCover}
            className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 border border-zinc-800 text-zinc-200"
            title="Save current frame as custom cover"
          >
            <Camera className="w-3.5 h-3.5" /> Set Cover
          </button>

          <button
            onClick={() => sendCmd('toggle-mute')}
            className="p-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 text-zinc-200"
          >
            {playerState.muted ? <VolumeX className="w-4 h-4" /> : <Volume2 className="w-4 h-4" />}
          </button>
          <input
            type="range"
            min={0}
            max={100}
            value={playerState.muted ? 0 : playerState.volume}
            onChange={(e) => sendCmd('volume', Number(e.target.value))}
            title="Volume (↑ / ↓)"
            className="w-20 accent-indigo-500"
          />
        </div>
      </div>
    </div>
  )
}

// Neutral Boss Key / Lock Screen
function LockScreen({ onUnlock }: Readonly<{ onUnlock: () => void }>) {
  const [pinInput, setPinInput] = useState('')
  const [pinError, setPinError] = useState('')
  const pinRef = useRef<HTMLInputElement>(null)

  useEffect(() => pinRef.current?.focus(), [])

  const handleUnlock = (e: React.FormEvent) => {
    e.preventDefault()
    if (pinInput === DEFAULT_PIN) onUnlock()
    else setPinError('Incorrect PIN (spike default: 1234)')
  }

  return (
    <div className="h-screen w-screen bg-zinc-950 flex items-center justify-center">
      <div className="titlebar absolute inset-x-0 top-0 h-10 flex justify-end" onDoubleClick={titlebarDoubleClick}>
        <WindowControls />
      </div>
      <form
        onSubmit={handleUnlock}
        className="w-80 rounded-2xl bg-zinc-900 border border-zinc-800 p-6 flex flex-col gap-4 shadow-2xl"
      >
        <div className="flex items-center gap-2 text-zinc-200 font-semibold">
          <Lock className="w-5 h-5 text-zinc-400" />
          <span>Workspace Locked</span>
        </div>
        <p className="text-xs text-zinc-500">
          Playback paused and muted. Enter PIN to continue (spike default: <code>1234</code>).
        </p>
        <input
          type="password"
          ref={pinRef}
          value={pinInput}
          onChange={(e) => setPinInput(e.target.value)}
          placeholder="PIN"
          className="w-full px-3 py-2 rounded-lg bg-zinc-950 border border-zinc-700 text-zinc-100 text-sm focus:outline-none focus:border-indigo-500"
        />
        {pinError && <div className="text-xs text-red-400">{pinError}</div>}
        <button
          type="submit"
          className="w-full py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium transition"
        >
          Unlock
        </button>
      </form>
    </div>
  )
}

export default function App() {
  const [volumes, setVolumes] = useState<Volume[]>([])
  const [items, setItems] = useState<ItemSummary[]>([])
  const [cacheBust, setCacheBust] = useState(1)
  const [query, setQuery] = useState('')
  const [roleFilter, setRoleFilter] = useState<string>('')
  const [minRating, setMinRating] = useState<number>(0)
  const [unwatchedOnly, setUnwatchedOnly] = useState(false)
  const [randomSeed, setRandomSeed] = useState(0)
  const [scanning, setScanning] = useState(false)

  // Player & inspector state
  const [activeItem, setActiveItem] = useState<ItemDetail | null>(null)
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
    itemId: '',
    error: '',
  })
  const [newTag, setNewTag] = useState('')
  const [newPerformer, setNewPerformer] = useState('')
  const [newMarkerTitle, setNewMarkerTitle] = useState('')
  const [editTitle, setEditTitle] = useState('')
  const [editNotes, setEditNotes] = useState('')
  const [playerError, setPlayerError] = useState('')
  const [toast, setToast] = useState('')

  // Boss key / PIN lock
  const [locked, setLocked] = useState(false)

  const videoSlotRef = useRef<HTMLDivElement | null>(null)

  const showToast = useCallback((msg: string) => {
    setToast(msg)
    window.setTimeout(() => setToast(''), 2200)
  }, [])

  const refreshLibrary = useCallback(async () => {
    try {
      const [vols, list] = await Promise.all([
        api.listVolumes(),
        api.listItems({
          query,
          role: roleFilter || undefined,
          minRating: minRating || undefined,
          unwatched: unwatchedOnly || undefined,
          random: randomSeed > 0,
        }),
      ])
      setVolumes(vols || [])
      setItems(list || [])
    } catch {
      // Backend may still be starting up
    }
  }, [query, roleFilter, minRating, unwatchedOnly, randomSeed])

  useEffect(() => {
    const t = window.setTimeout(refreshLibrary, 120)
    return () => window.clearTimeout(t)
  }, [refreshLibrary])

  // Subscribe to Wails backend events
  useEffect(() => {
    const off1 = api.onEvent('media:updated', () => {
      setCacheBust((c) => c + 1)
      void refreshLibrary()
    })
    const off2 = api.onEvent('library:changed', () => {
      void refreshLibrary()
    })
    const off3 = api.onEvent('player:state', (st) => {
      if (st && typeof st === 'object') {
        setPlayerState(st as PlayerState)
      }
    })
    return () => {
      off1()
      off2()
      off3()
    }
  }, [refreshLibrary])

  // Keep native mpv child HWND flush inside videoSlotRef
  const syncBounds = useCallback(() => {
    if (!activeItem || locked || playerError || !videoSlotRef.current) {
      api.playerHide().catch(() => {})
      return
    }
    const rect = videoSlotRef.current.getBoundingClientRect()
    api
      .playerSetBounds(rect.left, rect.top, rect.width, rect.height, window.devicePixelRatio || 1)
      .catch(() => {})
  }, [activeItem, locked, playerError])

  useEffect(() => {
    syncBounds()
    const el = videoSlotRef.current
    if (!el) return
    const ro = new ResizeObserver(syncBounds)
    ro.observe(el)
    window.addEventListener('resize', syncBounds)
    return () => {
      ro.disconnect()
      window.removeEventListener('resize', syncBounds)
    }
  }, [syncBounds])

  const triggerBossKey = useCallback(() => {
    setLocked(true)
    api.bossKeyActivate().catch(() => {})
  }, [])

  const sendCmd = useCallback(
    (action: string, value = 0) => {
      api.playerCommand(action, value).catch((err) => {
        const msg = err instanceof Error ? err.message : String(err)
        showToast(`Player error: ${msg}`)
      })
    },
    [showToast],
  )

  // Keyboard shortcuts
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.shiftKey && e.key.toLowerCase() === 'h') {
        e.preventDefault()
        triggerBossKey()
        return
      }
      if (locked) return
      const el = e.target as HTMLInputElement
      // The volume slider keeps focus after a click; shortcuts must still work then.
      if (['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) && el.type !== 'range') return
      if (!activeItem) return

      if (e.code === 'Space') {
        e.preventDefault()
        sendCmd('toggle-pause')
      } else if (e.code === 'ArrowLeft') {
        e.preventDefault()
        sendCmd('seek-rel', -5000)
      } else if (e.code === 'ArrowRight') {
        e.preventDefault()
        sendCmd('seek-rel', 5000)
      } else if (e.code === 'ArrowUp' || e.code === 'ArrowDown') {
        e.preventDefault()
        sendCmd('volume-rel', e.code === 'ArrowUp' ? 5 : -5)
      } else if (e.key.toLowerCase() === 'm') {
        sendCmd('toggle-mute')
      } else if (e.key === 'Escape') {
        void closePlayer()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [activeItem, locked, triggerBossKey, sendCmd])

  const openItem = async (id: string) => {
    setPlayerError('')
    setPlayerState((s) => ({ ...s, positionMs: 0, durationMs: 0, loopA: null, loopB: null }))
    const detail = await api.getItemDetail(id)
    setActiveItem(detail)
    setEditTitle(detail.title)
    setEditNotes(detail.notes)
    try {
      await api.playItem(id)
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err)
      setPlayerError(msg)
      showToast(`Playback failed: ${msg}`)
    }
  }

  const closePlayer = async () => {
    setPlayerError('')
    await api.playerStop().catch(() => {})
    setActiveItem(null)
    await refreshLibrary()
  }

  const reloadDetail = async (id: string) => {
    const d = await api.getItemDetail(id)
    // A save triggered by leaving the player must not reopen it.
    setActiveItem((cur) => (cur?.id === id ? d : cur))
    setEditTitle(d.title)
    setEditNotes(d.notes)
    await refreshLibrary()
  }

  const handleSaveMeta = async (ratingOverride?: number) => {
    if (!activeItem) return
    if (ratingOverride === undefined && editTitle === activeItem.title && editNotes === activeItem.notes) return
    const r = ratingOverride ?? activeItem.rating ?? 0
    await api.updateItemMeta(activeItem.id, editTitle || activeItem.title, r, editNotes)
    await reloadDetail(activeItem.id)
    showToast('Saved metadata')
  }

  const handleAddTag = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!activeItem || !newTag.trim()) return
    await api.addTag(activeItem.id, newTag.trim())
    setNewTag('')
    await reloadDetail(activeItem.id)
  }

  const handleAddPerformer = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!activeItem || !newPerformer.trim()) return
    await api.addPerformer(activeItem.id, newPerformer.trim())
    setNewPerformer('')
    await reloadDetail(activeItem.id)
  }

  const handleAddMarker = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!activeItem) return
    const title = newMarkerTitle.trim() || `Mark @ ${formatTime(playerState.positionMs)}`
    await api.addMarker(activeItem.id, title, playerState.positionMs)
    setNewMarkerTitle('')
    await reloadDetail(activeItem.id)
    showToast('Marker added')
  }

  const handleCaptureCover = async () => {
    if (!activeItem) return
    try {
      await api.captureFrameCover(activeItem.id)
    } catch (err) {
      showToast(`Could not save cover: ${err}`)
      return
    }
    setCacheBust((c) => c + 1)
    await reloadDetail(activeItem.id)
    showToast('Saved current frame as custom cover')
  }

  if (locked) return <LockScreen onUnlock={() => setLocked(false)} />

  return (
    <div className="h-screen w-screen bg-[#0a0b0e] text-zinc-100 flex flex-col overflow-hidden">
      {/* Top Bar */}
      <header
        className="titlebar h-14 shrink-0 pl-4 border-b border-zinc-800/80 bg-zinc-950/90 flex items-center gap-3 whitespace-nowrap"
        onDoubleClick={titlebarDoubleClick}
      >
        {activeItem ? (
          <button
            onClick={closePlayer}
            className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-sm text-zinc-200 transition"
          >
            <ArrowLeft className="w-4 h-4" />
            Library
          </button>
        ) : (
          <div className="hidden lg:flex items-center gap-2 font-semibold tracking-tight text-sm text-zinc-200 pr-2">
            <img src={iconUrl} alt="" className="w-6 h-6" />
            <span>
              Reelkeeping <span className="text-xs text-indigo-400 font-normal">spike</span>
            </span>
          </div>
        )}

        {!activeItem && (
          <>
            <div className="relative flex-1 min-w-0 max-w-md">
              <Search className="w-4 h-4 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search Thai or English titles…"
                className="w-full pl-9 pr-3 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-indigo-500"
              />
            </div>

            <div className="flex items-center gap-1">
              {['', 'inbox', 'library', 'archive'].map((r) => (
                <button
                  key={r || 'all'}
                  onClick={() => setRoleFilter(r)}
                  className={`px-2.5 py-1 rounded-md text-xs font-medium capitalize transition ${
                    roleFilter === r
                      ? 'bg-indigo-600 text-white'
                      : 'bg-zinc-900 text-zinc-400 hover:text-zinc-200 border border-zinc-800'
                  }`}
                >
                  {r || 'All'}
                </button>
              ))}
            </div>

            <button
              onClick={() => setMinRating((r) => (r === 4 ? 0 : 4))}
              className={`px-2.5 py-1 rounded-md text-xs flex items-center gap-1 border transition ${
                minRating >= 4
                  ? 'bg-amber-500/20 border-amber-500/60 text-amber-300'
                  : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200'
              }`}
              title="4+ stars"
            >
              <Star className="w-3.5 h-3.5" /> 4+
            </button>

            <button
              onClick={() => setUnwatchedOnly((u) => !u)}
              className={`px-2.5 py-1 rounded-md text-xs border transition ${
                unwatchedOnly
                  ? 'bg-emerald-500/20 border-emerald-500/60 text-emerald-300'
                  : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200'
              }`}
            >
              Unwatched
            </button>

            <button
              onClick={() => setRandomSeed((s) => (s === 0 ? Date.now() : 0))}
              className={`p-1.5 rounded-md border transition ${
                randomSeed > 0
                  ? 'bg-indigo-500/20 border-indigo-500/60 text-indigo-300'
                  : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200'
              }`}
              title="Shuffle"
            >
              <Shuffle className="w-4 h-4" />
            </button>
          </>
        )}

        <div className="ml-auto flex items-center gap-2">
          {!activeItem && (
            <>
              <button
                onClick={async () => {
                  try {
                    const res = await api.addVolumeWithDialog('library')
                    if (res?.state === 'aborted') showToast(res.message)
                  } catch (err) {
                    showToast(`Could not add folder: ${err}`)
                  }
                  await refreshLibrary()
                }}
                title="Add Folder"
                className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 border border-zinc-800 text-xs text-zinc-200 transition"
              >
                <FolderPlus className="w-3.5 h-3.5" /> <span className="hidden xl:inline">Add Folder</span>
              </button>
              <button
                onClick={async () => {
                  setScanning(true)
                  const results = await api.rescanAll()
                  await refreshLibrary()
                  setScanning(false)
                  const aborted = results?.find((r) => r.state === 'aborted')
                  showToast(aborted ? `Scan incomplete: ${aborted.message}` : 'Scan complete')
                }}
                title="Rescan"
                className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-zinc-900 hover:bg-zinc-800 border border-zinc-800 text-xs text-zinc-200 transition"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
                <span className="hidden xl:inline">Rescan</span>
              </button>
            </>
          )}
          <button
            onClick={triggerBossKey}
            className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-zinc-900 hover:bg-red-950/70 border border-zinc-800 hover:border-red-700/60 text-xs text-zinc-300 hover:text-red-200 transition"
            title="Boss Key (Ctrl+Shift+H)"
          >
            <EyeOff className="w-3.5 h-3.5" />
            Hide
          </button>
        </div>
        <WindowControls />
      </header>

      {/* Main Content */}
      {!activeItem ? (
        <main className="flex-1 overflow-y-auto p-4">
          {volumes.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 mb-4 text-xs text-zinc-400">
              {volumes.map((v) => (
                <span
                  key={v.id}
                  className="px-2 py-1 rounded-md bg-zinc-900 border border-zinc-800 flex items-center gap-1.5"
                >
                  <span
                    className={`w-1.5 h-1.5 rounded-full ${v.online ? 'bg-emerald-400' : 'bg-amber-400'}`}
                  />
                  <span className="text-zinc-200">{v.label}</span>
                  <span className="text-zinc-500 uppercase text-[10px]">{v.role}</span>
                  <span className="text-zinc-500">({v.itemCount})</span>
                </span>
              ))}
            </div>
          )}

          {items.length === 0 ? (
            <div className="h-[60vh] flex flex-col items-center justify-center text-zinc-500 gap-2">
              <div className="text-sm">No videos match the current filter.</div>
              <div className="text-xs">Add a folder or drop MP4 / MKV / TS / WebM files into sample-media.</div>
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4">
              {items.map((item) => (
                <MediaCard key={item.id} item={item} cacheBust={cacheBust} onOpen={openItem} />
              ))}
            </div>
          )}
        </main>
      ) : (
        /* Docked Player + Right Inspector (Zero WebView overlap over native mpv HWND) */
        <div className="flex-1 flex overflow-hidden">
          <div className="flex-1 flex flex-col min-w-0 bg-black">
            {/* Native mpv popup window tracks this black container; the left gap keeps the window edge grabbable */}
            <div ref={videoSlotRef} className="flex-1 ml-1.5 bg-black relative min-h-[240px] flex items-center justify-center">
              {playerError && (
                <div className="max-w-md px-4 py-3 rounded-lg bg-red-950/70 border border-red-700/60 text-xs text-red-200 text-center">
                  <div className="font-semibold mb-1">Could not play this video</div>
                  <div className="text-red-300/90 break-words">{playerError}</div>
                </div>
              )}
            </div>

            <PlayerControls
              item={activeItem}
              playerState={playerState}
              cacheBust={cacheBust}
              sendCmd={sendCmd}
              onCaptureCover={handleCaptureCover}
            />
          </div>

          {/* Right Docked Inspector Drawer */}
          <aside className="w-80 shrink-0 border-l border-zinc-800/80 bg-zinc-950/95 overflow-y-auto p-4 flex flex-col gap-5 text-xs">
            <div className="flex flex-col gap-2">
              <label htmlFor="edit-title" className="text-[11px] uppercase tracking-wider text-zinc-500 font-semibold">
                Title
              </label>
              <input
                id="edit-title"
                value={editTitle}
                onChange={(e) => setEditTitle(e.target.value)}
                onBlur={() => handleSaveMeta()}
                className="w-full px-2.5 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-100 text-sm focus:outline-none focus:border-indigo-500"
              />
              <div className="flex items-center gap-1 pt-1">
                {[1, 2, 3, 4, 5].map((n) => (
                  <button
                    key={n}
                    onClick={() => handleSaveMeta(activeItem.rating === n ? 0 : n)}
                    className="p-0.5"
                  >
                    <Star
                      className={`w-5 h-5 ${
                        (activeItem.rating ?? 0) >= n
                          ? 'fill-amber-400 text-amber-400'
                          : 'text-zinc-700 hover:text-zinc-500'
                      }`}
                    />
                  </button>
                ))}
              </div>
            </div>

            {/* Technical info */}
            <div className="rounded-lg bg-zinc-900/70 border border-zinc-800/80 p-2.5 flex flex-col gap-1 text-[11px] text-zinc-400">
              <div>
                <span className="text-zinc-500">Format:</span> {activeItem.container} ·{' '}
                {activeItem.videoCodec} / {activeItem.audioCodec}
              </div>
              <div>
                <span className="text-zinc-500">Resolution:</span> {activeItem.width}×{activeItem.height}{' '}
                · {formatSize(activeItem.sizeBytes)}
              </div>
              <div className="truncate" title={activeItem.relativePath}>
                <span className="text-zinc-500">File:</span> {activeItem.relativePath}
              </div>
            </div>

            {/* Tags */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] uppercase tracking-wider text-zinc-500 font-semibold">
                <TagIcon className="w-3.5 h-3.5" /> Tags
              </div>
              <div className="flex flex-wrap gap-1.5">
                {activeItem.tags.map((t) => (
                  <span
                    key={t}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-indigo-500/20 border border-indigo-500/40 text-indigo-200"
                  >
                    {t}
                    <button
                      onClick={async () => {
                        await api.removeTag(activeItem.id, t)
                        await reloadDetail(activeItem.id)
                      }}
                    >
                      <X className="w-3 h-3 hover:text-white" />
                    </button>
                  </span>
                ))}
              </div>
              <form onSubmit={handleAddTag} className="flex gap-1.5">
                <input
                  value={newTag}
                  onChange={(e) => setNewTag(e.target.value)}
                  placeholder="Add tag…"
                  className="flex-1 px-2.5 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-100 focus:outline-none focus:border-indigo-500"
                />
                <button
                  type="submit"
                  className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200"
                >
                  Add
                </button>
              </form>
            </div>

            {/* Performers */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] uppercase tracking-wider text-zinc-500 font-semibold">
                <User className="w-3.5 h-3.5" /> Performers
              </div>
              <div className="flex flex-wrap gap-1.5">
                {activeItem.performers.map((p) => (
                  <span
                    key={p}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-zinc-800 border border-zinc-700 text-zinc-200"
                  >
                    {p}
                    <button
                      onClick={async () => {
                        await api.removePerformer(activeItem.id, p)
                        await reloadDetail(activeItem.id)
                      }}
                    >
                      <X className="w-3 h-3 hover:text-white" />
                    </button>
                  </span>
                ))}
              </div>
              <form onSubmit={handleAddPerformer} className="flex gap-1.5">
                <input
                  value={newPerformer}
                  onChange={(e) => setNewPerformer(e.target.value)}
                  placeholder="Add performer…"
                  className="flex-1 px-2.5 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-100 focus:outline-none focus:border-indigo-500"
                />
                <button
                  type="submit"
                  className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200"
                >
                  Add
                </button>
              </form>
            </div>

            {/* Scene Markers */}
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-1.5 text-[11px] uppercase tracking-wider text-zinc-500 font-semibold">
                <BookmarkPlus className="w-3.5 h-3.5" /> Scene Markers
              </div>
              <form onSubmit={handleAddMarker} className="flex gap-1.5">
                <input
                  value={newMarkerTitle}
                  onChange={(e) => setNewMarkerTitle(e.target.value)}
                  placeholder={`Mark @ ${formatTime(playerState.positionMs)}`}
                  className="flex-1 px-2.5 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-100 focus:outline-none focus:border-indigo-500"
                />
                <button
                  type="submit"
                  className="px-2.5 py-1.5 rounded-lg bg-amber-500/20 hover:bg-amber-500/30 border border-amber-500/50 text-amber-200"
                >
                  + Mark
                </button>
              </form>
              <div className="flex flex-col gap-1">
                {activeItem.markers.map((m) => (
                  <div
                    key={m.id}
                    className="flex items-center justify-between px-2 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 hover:border-amber-500/40"
                  >
                    <button
                      onClick={() => api.playerCommand('seek-abs', m.positionMs)}
                      className="flex items-center gap-2 text-left flex-1 min-w-0"
                    >
                      <span className="font-mono text-amber-300 shrink-0">
                        {formatTime(m.positionMs)}
                      </span>
                      <span className="truncate text-zinc-200">{m.title}</span>
                    </button>
                    <button
                      onClick={async () => {
                        await api.deleteMarker(m.id)
                        await reloadDetail(activeItem.id)
                      }}
                      className="text-zinc-600 hover:text-red-400 pl-2"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))}
              </div>
            </div>

            {/* Notes */}
            <div className="flex flex-col gap-2">
              <label htmlFor="edit-notes" className="text-[11px] uppercase tracking-wider text-zinc-500 font-semibold">
                Notes
              </label>
              <textarea
                id="edit-notes"
                rows={4}
                value={editNotes}
                onChange={(e) => setEditNotes(e.target.value)}
                onBlur={() => handleSaveMeta()}
                placeholder="Notes…"
                className="w-full px-2.5 py-1.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-100 resize-none focus:outline-none focus:border-indigo-500"
              />
            </div>
          </aside>
        </div>
      )}

      {toast && (
        <div className="fixed bottom-5 left-1/2 -translate-x-1/2 px-4 py-2 rounded-full bg-zinc-800 border border-zinc-700 text-xs text-zinc-100 shadow-lg z-50">
          {toast}
        </div>
      )}
    </div>
  )
}
