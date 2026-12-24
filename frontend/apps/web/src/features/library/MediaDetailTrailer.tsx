import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Play } from "lucide-react";
import { ICON } from "@/constants/iconSizes";
import { useTranslation } from "react-i18next";
import { useMusicPlayerStore } from "@evey/store";
import { languageDisplayName, type V1Trailer } from "@evey/api";
import { trailerTarget } from "@evey/client";
import { useFocusTrap } from "@/hooks/useFocusTrap";

// A trailer served as a file or an HLS stream plays in our own <video>
// (media-src https:). Safari reads HLS natively; elsewhere hls.js attaches it,
// loaded only when such a trailer is opened.
function TrailerVideo({ src, hls, title }: { src: string; hls: boolean; title: string }) {
  const videoRef = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    if (!hls || video.canPlayType("application/vnd.apple.mpegurl")) {
      video.src = src;
      return;
    }
    let destroyed = false;
    let player: { destroy(): void } | null = null;
    void import("hls.js").then(({ default: Hls }) => {
      if (destroyed || !Hls.isSupported()) return;
      const h = new Hls();
      h.loadSource(src);
      h.attachMedia(video);
      player = h;
    });
    return () => {
      destroyed = true;
      player?.destroy();
    };
  }, [src, hls]);

  return (
    <video
      ref={videoRef}
      title={title}
      className="w-full h-full rounded bg-black"
      controls
      autoPlay
      playsInline
    />
  );
}

function TrailerPlayer({ trailer, userLang, name }: { trailer: V1Trailer; userLang: string; name?: string }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const dialogRef = useRef<HTMLDivElement>(null);
  useFocusTrap(dialogRef, open);
  const pauseMusic = useMusicPlayerStore((s) => s.pauseExternal);
  const resumeMusic = useMusicPlayerStore((s) => s.resumeExternal);

  // Pause the global mini-player while a trailer modal is open so we don't
  // have music competing with trailer audio. Resume on close.
  useEffect(() => {
    if (!open) return;
    pauseMusic();
    return () => { resumeMusic(); };
  }, [open, pauseMusic, resumeMusic]);

  // Close the trailer dialog on Escape (keyboard/a11y parity with shared Modal).
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open]);

  const needsSubtitles = (trailer.language || "en") !== userLang;

  const embedParams = (() => {
    if (trailer.site?.toLowerCase() === "youtube") {
      const params = new URLSearchParams({ autoplay: "1", rel: "0" });
      if (needsSubtitles) {
        params.set("cc_load_policy", "1");
        params.set("cc_lang_pref", userLang);
      }
      return params;
    }
    return new URLSearchParams({ autoplay: "1" });
  })();
  const target = trailerTarget(trailer, embedParams);
  if (!target && (!trailer.key || !trailer.site)) return null;

  const buttonClass = "flex items-center gap-2 px-4.5 py-2.5 rounded phone:rounded-[var(--radius-md)] text-base leading-snug font-medium transition-colors-fast bg-[var(--overlay-border-subtle)] text-[var(--text)] border border-[var(--border)]";
  const label = (
    <>
      <Play size={ICON.md} fill="currentColor" />
      {t("media.detail.trailer")}
      {name && <span className="hidden phone:inline text-[var(--text-muted)]">{name}</span>}
      {needsSubtitles && target?.kind === "embed" && (
        <span className="text-xs px-1 rounded bg-[var(--overlay-btn-bg)] text-[var(--text-muted)]">
          CC
        </span>
      )}
    </>
  );

  // A page no known site describes opens in a new tab: our CSP cannot list
  // every provider's player, and a tab is not bound by it.
  if (target?.kind === "link") {
    return (
      <a href={target.href} target="_blank" rel="noopener noreferrer" className={buttonClass}>
        {label}
      </a>
    );
  }

  return (
    <>
      <button onClick={() => setOpen(true)} className={buttonClass}>
        {label}
      </button>

      {open && createPortal(
        <div
          className="fixed inset-0 z-overlay flex items-center justify-center p-4 bg-[var(--overlay-scrim)]"
          onClick={() => setOpen(false)}
        >
          <div
            ref={dialogRef}
            role="dialog"
            aria-modal="true"
            aria-label={t("media.detail.trailer")}
            className="relative w-full max-w-[min(56rem,calc((100dvh-6rem)*16/9))] aspect-video"
            onClick={(e) => e.stopPropagation()}
          >
            {target?.kind === "video" ? (
              <TrailerVideo src={target.src} hls={target.hls} title={t("media.detail.trailer")} />
            ) : target?.kind === "embed" ? (
              <iframe
                src={target.src}
                title={t("media.detail.trailer")}
                className="w-full h-full rounded"
                allow="autoplay; fullscreen"
                allowFullScreen
              />
            ) : (
              <div className="w-full h-full flex items-center justify-center bg-[var(--surface)] rounded-[var(--radius-md)] text-[var(--text-muted)]">
                {t("media.detail.unsupportedPlatform", { platform: trailer.site })}
              </div>
            )}
            <button
              onClick={() => setOpen(false)}
              className="absolute -top-10 right-0 phone:h-10 phone:px-3 text-white/70 hover:text-white text-sm"
              aria-label={t("media.detail.close")}
            >
              {t("media.detail.close")} ✕
            </button>
          </div>
        </div>,
        document.body,
      )}
    </>
  );
}

export function TrailerSection({ trailers }: { trailers?: V1Trailer[] }) {
  const { i18n } = useTranslation();
  if (!trailers || trailers.length === 0) return null;

  const userLang = i18n.language.split("-")[0];

  const sorted = [...trailers].sort((a, b) => {
    const aLang = a.language || "en";
    const bLang = b.language || "en";
    if (aLang === userLang && bLang !== userLang) return -1;
    if (bLang === userLang && aLang !== userLang) return 1;
    if (aLang === "en" && bLang !== "en") return -1;
    if (bLang === "en" && aLang !== "en") return 1;
    if (a.official && !b.official) return -1;
    if (!a.official && b.official) return 1;
    return 0;
  });

  const display = sorted.slice(0, 3);

  // Several trailers are told apart by their language, numbered when it repeats.
  const languages = display.map((d) => languageDisplayName(d.language || "en", i18n.language) ?? "");
  const nameOf = (i: number) => {
    if (display.length < 2) return undefined;
    const same = languages.filter((l) => l === languages[i]).length > 1;
    const rank = languages.slice(0, i + 1).filter((l) => l === languages[i]).length;
    return same ? `${languages[i]} ${rank}`.trim() : languages[i];
  };

  return (
    <div className="flex flex-wrap gap-2 pt-1">
      {display.map((t, i) => (
        <TrailerPlayer key={`${t.key}-${i}`} trailer={t} userLang={userLang} name={nameOf(i)} />
      ))}
    </div>
  );
}
