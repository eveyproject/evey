#!/bin/sh
# record.sh <checkout of evey-plugin-weather>: records the sky videos of
# assets/sky and the rain and snow of assets/fx from the weather theme's own
# renderer.
#
# The theme draws its clouds, rain and snow over a transparent canvas, the
# page showing through. The skies are recorded dry, each frame laid over the
# colour of Evey's page; the rain and the snow alone, over black, for the
# plugin to lay over any sky in "screen". In both the last fifth of the
# loop is blended into its start so it has no seam. The sun and the moon are the theme's, behind its clouds. The
# theme sizes them by the frame's height, so the skies are recorded twice:
# wide for a screen's band, and in the shape of a phone's frame.
#
# Needs the checkout's node_modules (npm ci), Playwright from tests/e2e and
# ffmpeg with libx264.
set -eu
WEATHER=$(cd "$1" && pwd)
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/../../assets/sky"
FX="$HERE/../../assets/fx"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

"$WEATHER/node_modules/.bin/esbuild" "$HERE/entry.ts" --bundle --format=iife --target=es2019 \
  --alias:@weather="$WEATHER/src" --loader:.jpg=dataurl --outfile="$WORK/sky.js" --log-level=warning
echo '<!doctype html><html><body><script src="sky.js"></script></body></html>' > "$WORK/index.html"
# encode <frames> <skies> <effects> <width>x<height>: the skies over the
# colour of the page, the rain and the snow over black, brightened, in a
# three-second loop (falling drops show no repeat). A clear sky is mostly
# the moon's or the sun's glow on a flat colour, where a stronger compression
# shows rings: it is kept finer, and a clear night, which does not move,
# nearly as drawn, at little cost.
encode() {
  mkdir -p "$2" "$3"
  for d in "$1"/*/; do
    n=$(basename "$d")
    case $n in
      fx-*) bg=black; look=",lutrgb=r=val*1.6:g=val*1.6:b=val*1.6"; out="$3/${n#fx-}"; len=60; crf=34 ;;
      clear-night-*) bg=0x0c1220; look=""; out="$2/$n"; len=150; crf=12 ;;
      clear-*) bg=0x0c1220; look=""; out="$2/$n"; len=150; crf=22 ;;
      *) bg=0x0c1220; look=""; out="$2/$n"; len=150; crf=30 ;;
    esac
    x0=$((len / 5)); x1=$((len - x0))
    ffmpeg -loglevel error -y -framerate 20 -i "$d/%04d.png" -f lavfi -i "color=c=$bg:s=$4:r=20" -filter_complex "\
[1][0]overlay=shortest=1$look,format=yuv420p,split=3[a][b][c];\
[a]trim=start_frame=0:end_frame=$x0,setpts=PTS-STARTPTS[head];\
[b]trim=start_frame=$x0:end_frame=$x1,setpts=PTS-STARTPTS[mid];\
[c]trim=start_frame=$x1:end_frame=$len,setpts=PTS-STARTPTS[tail];\
[tail][head]blend=all_expr='A*(1-N/$x0)+B*(N/$x0)'[x];[x][mid]concat=n=2:v=1[v]" \
      -map "[v]" -c:v libx264 -preset slow -crf $crf -x264-params aq-mode=3 -profile:v high -pix_fmt yuv420p -movflags +faststart -an "$out.mp4"
    case $n in fx-*) ;; *) ffmpeg -loglevel error -y -i "$out.mp4" -frames:v 1 -q:v 7 "$out.jpg" ;; esac
    echo "$(basename "$out").mp4 $(($(wc -c < "$out.mp4") / 1024)) kB"
  done
}

rm -rf "$OUT" "$FX"
node "$HERE/record.mjs" "$WORK/index.html" "$WORK/wide" 2560 298 150
encode "$WORK/wide" "$OUT" "$FX" 2560x298
node "$HERE/record.mjs" "$WORK/index.html" "$WORK/phone" 1080 648 150
encode "$WORK/phone" "$OUT/phone" "$FX/phone" 1080x648
