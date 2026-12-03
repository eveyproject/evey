// A native player resumed after a long pause starts its audio clock before the
// video renderer has a frame (the codec restarts from the last keyframe): a
// frozen picture with the sound running, then a jump. A seek in place on the
// resume makes the player wait for that first frame before anything runs.
export const RESUME_NUDGE_MIN_PAUSE_MS = 4000;
const NUDGE_OFFSET_SEC = 0.01;

export function shouldNudgeOnResume(pausedForMs: number): boolean {
  return pausedForMs >= RESUME_NUDGE_MIN_PAUSE_MS;
}

export interface ResumeNudger {
  /** Feed every playingChange. Returns true when it seeked in place. */
  playing(playing: boolean): boolean;
  /** Feed every statusChange: true while the player loads (a seek, a stall). */
  loading(loading: boolean): void;
}

// resumeNudger seeks in place on a resume that follows a long pause. A pause
// is time spent neither playing nor loading: a seek or a stall also stops the
// playback, but the player comes out of it on a fresh frame by itself, and a
// seek in place there only loads the same segment again. The clock restarts
// when a load ends, so a pause that follows a seek counts from that seek.
export function resumeNudger(seekBy: (sec: number) => void, now: () => number = Date.now): ResumeNudger {
  let isPlaying = true;
  let isLoading = false;
  let pausedAt: number | null = null;
  return {
    playing(playing) {
      isPlaying = playing;
      if (!playing) {
        if (pausedAt === null && !isLoading) pausedAt = now();
        return false;
      }
      const since = pausedAt === null ? 0 : now() - pausedAt;
      pausedAt = null;
      if (!shouldNudgeOnResume(since)) return false;
      seekBy(NUDGE_OFFSET_SEC);
      return true;
    },
    loading(loading) {
      isLoading = loading;
      if (loading) pausedAt = null;
      else if (!isPlaying) pausedAt = now();
    },
  };
}
