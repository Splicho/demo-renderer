# Demo Renderer

A Windows terminal app that scans Quake Live `.dm_91` demos for frag candidates and renders selected clips through WolfcamQL. Render checkpoints let interrupted batches resume later.

![Demo Renderer full-screen menu](screenshots/demo-renderer-menu.png)

## Interface

The full-screen menu uses the arrow keys or `j`/`k` to move, Enter to open an option, and `q` to quit. It is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

The menu offers:

1. **Scan demos** — select any combination of the five UDT pattern families and six extra filters.
2. **Render clips** — choose a batch size and render preset, then resume anytime.
3. **Queue and render status** — check completed and remaining clips.
4. **Open folders** — open candidate, rendered, and log folders.
5. **Edit settings** — open `config.json` in Notepad and reload it.

## Prerequisites

- Windows 10 or 11.
- Quake Live demo files, normally `.dm_91`.
- WolfcamQL installed.
- A recent FFmpeg build with libx264 and AAC available in the configured `ffmpeg_dir` or on PATH.
- Go 1.24.2 or newer is only required to build from source.

On first run, the app creates a local `config.json` from built-in defaults. Edit it from the menu if your paths differ. `config.example.json` shows the available settings. Default output is 2560×1440 at 60 fps, H.264 CRF 18. Wolfcam runs hidden with audio device output disabled.

## Render options

Choose 20, 50, 100, all remaining clips, or a custom count. Presets include 1080p, 1440p/2K, and 4K UHD at 30 or 60 fps, plus custom width, height, and frame rate. Each preset has its own output folder and resume checkpoint.

After selecting a preset, press Enter for **Color only** or choose **2** for **Color + depth map**. The second option captures both layers in one Wolfcam pass. It saves `clip.mp4` and `clip-depth.mp4` in the preset’s `with-depth` folder. The grayscale map uses Wolfcam’s `mme_depthFocus` and `mme_depthRange` settings.

Depth mode requires a Wolfcam build with `mme_saveDepth` support and `ffprobe.exe` alongside FFmpeg. The app checks dimensions, frame rate and frame count before marking a pair complete. Paired renders have separate checkpoints, so you can select depth after a color-only batch without overwriting earlier clips.

## Progress and resuming

Scanning now uses a centered Bubble Tea screen with a live Charmbracelet Bubbles progress bar. Queue progress uses the same component. Demo cutting uses an animated loading bar, and the render bar compares FFmpeg frame counts with the requested duration. Elapsed time includes loading and encoding. The batch pauses on encoder errors or two minutes without new frames or file growth. Older installations should update `ffmpeg_dir` if it points to the 2013 Wolf Whisperer encoder. Press Ctrl+C to stop a render batch. Completed clips stay checkpointed in `state.json`.

## Scan demos

Move with ↑/↓ and press Space to toggle a filter. Press X to clear, A to select everything, or Enter to scan. The defaults include flick rails, mid-air frags, frag sequences, clutch wins and both LG filters. Double rails are opt-in.

For **3+ kills only**, press X, enable Frag sequences with Space and press Enter. Use ←/→ on either sequence row to change the shared minimum from 3 to 10. Other patterns can qualify with fewer kills. Scan again to apply changes to an existing queue.

| UDT pattern | What it finds |
|---|---|
| Double rails / multi-rails | Two or more rail kills by the tracked player in one snapshot |
| Flick rails | Rail kills with at least 30° of aim movement over two snapshots and a peak of at least 600°/s over four |
| Mid-air frags | Rocket, grenade and BFG kills with 250 ms minimum air time. UDT also requires 500 units of projectile travel for rockets and BFG |
| Frag sequences | At least three kills by default, with up to four seconds between consecutive kills |
| Flag captures | Flag pickup through capture, including pickups away from base |

The extra filters track the demo recorder.

| Filter | What it finds |
|---|---|
| Clutch wins | Clan Arena rounds where the recorder is the last survivor against at least two opponents, gets enough kills to clear the original opposing count and survives a team score increase |
| High-accuracy LG kills | Lightning gun kills ending a burst of at least 12 shots with an estimated 50% or better accuracy. Use ←/→ to adjust from 30% to 100% in steps of five |
| LG pin candidates | An LG kill after at least six damage ticks aimed near the airborne victim over 350 ms or more, with no gap over 160 ms |
| Quick kill sequences | The same adjustable kill minimum with up to 3.5 seconds between consecutive kills |
| Airborne rockets | Rocket kills on airborne players, including splash kills |
| Every POV kill | All recorded POV kills, potentially a large queue |

LG accuracy estimates the share of ammo spent that coincides with damage increases. Missing snapshots, unlimited ammo or damage from another weapon can affect detection. Pins infer sustained airborne tracking from aim and player positions. Review them visually to distinguish knockback from a jump. Clutch detection needs round, player-count and score updates.

UDT player filters use the first-person view. Overlapping patterns can produce separate clips. A blank kill count means UDT returned a time window without an exact count.

A successful scan with hits replaces the queue. New queues identify each clip by demo, game state, category, victim and time range so changing filter order cannot transfer completion to an unrelated clip. Older queues still use rank-based checkpoints. Keep the bundled scanner and app together when upgrading.

## Build

```powershell
go build -o demo-renderer.exe .
```

## Credits and licenses

- [Uber Demo Tools (UDT)](https://github.com/mightycow/uberdemotools) provides demo parsing and cutting components. UDT is GPL-2.0; see `UDT_COPYING.txt` and `source/udt/COPYING.txt`.
- [WolfcamQL](https://github.com/brugal/wolfcamql) provides the demo playback and video rendering engine.
- [FFmpeg](https://ffmpeg.org/) encodes the rendered MP4 video.
- [Bubble Tea](https://github.com/charmbracelet/bubbletea) manages the full-screen keyboard interface; [Lip Gloss](https://github.com/charmbracelet/lipgloss) styles it; [Bubbles](https://github.com/charmbracelet/bubbles) provides progress bars.
- Quake Live demo format and game assets are © their respective owners; they are not included here.

The Demo Renderer Go app is MIT licensed. Third-party components retain their own licenses; see `THIRD_PARTY_NOTICES.txt`.




