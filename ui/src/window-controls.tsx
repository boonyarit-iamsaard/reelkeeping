import { Copy, Minus, Square, X } from "lucide-react";
import type { MouseEvent } from "react";
import { useEffect, useState } from "react";

export function titlebarDoubleClick(e: MouseEvent) {
  if (e.target instanceof Element && e.target.closest("button, input")) {
    return;
  }
  window.runtime?.WindowToggleMaximise();
}

export function WindowControls() {
  const [maximised, setMaximised] = useState(false);

  useEffect(() => {
    const sync = async () => {
      const max = (await window.runtime?.WindowIsMaximised()) ?? false;
      setMaximised(max);
      // Wails treats the screen edge as a resize handle even when maximised, which would swallow corner clicks on Close.
      if (window.wails) {
        window.wails.flags.enableResize = !max;
        if (max) {
          window.wails.flags.resizeEdge = undefined;
        }
      }
    };
    void sync();
    window.addEventListener("resize", sync);
    return () => window.removeEventListener("resize", sync);
  }, []);

  const base =
    "w-[46px] h-full flex items-center justify-center text-zinc-300 transition-colors";
  return (
    <div className="flex shrink-0 self-stretch">
      <button
        type="button"
        className={`${base} hover:bg-zinc-800`}
        aria-label="Minimize"
        onClick={() => window.runtime?.WindowMinimise()}
      >
        <Minus className="h-4 w-4" />
      </button>
      <button
        type="button"
        className={`${base} hover:bg-zinc-800`}
        aria-label={maximised ? "Restore" : "Maximize"}
        onClick={() => window.runtime?.WindowToggleMaximise()}
      >
        {maximised ? (
          <Copy className="h-3.5 w-3.5 -scale-x-100" />
        ) : (
          <Square className="h-3 w-3" />
        )}
      </button>
      <button
        type="button"
        className={`${base} hover:bg-red-600 hover:text-white`}
        aria-label="Close"
        onClick={() => window.runtime?.Quit()}
      >
        <X className="h-4 w-4" />
      </button>
    </div>
  );
}
