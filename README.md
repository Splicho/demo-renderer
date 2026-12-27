# Demo Renderer

A Windows terminal app that scans Quake Live `.dm_91` demos for event-based frag candidates and renders selected clips through WolfcamQL. It keeps a local completion checkpoint so interrupted batches resume at the next unfinished clip.

![Demo Renderer menu](screenshots/demo-renderer-menu.png)

## Start

Run `demo-renderer.exe`. The menu offers:

1. **Scan demos** — select multi-kill sequences, airborne rocket kills, multi-frag rail moments, or every POV kill.
2. **Render clips** — cuts each queued time range, saves the cut demo under `candidate_demos`, then renders an MP4 under `rendered`.
3. **Queue and render status** — see completed and remaining counts.
4. **Open folders** — open candidate, rendered, and log folders.
5. **Edit settings** — open `config.json` in Notepad and reload it.

Press Ctrl+C to stop the current batch. Completed clips remain checkpointed in `state.json`; start Render Clips again to continue. `candidate_queue.csv` can also be edited or replaced with another queue using its documented columns.

## Prerequisites

- Windows 10 or 11.
- Quake Live demo files, normally `.dm_91`.
- WolfcamQL installed.
- FFmpeg available in the configured `ffmpeg_dir` or on PATH.
- Go is only required to build from source. It is not required to run the executable.

On first run, the app creates a local `config.json` from built-in defaults. Edit it from the menu if your paths differ. `config.example.json` shows the available settings. Default output is 2560×1440 at 60 fps, H.264 CRF 18. Wolfcam runs hidden with audio device output disabled.

## Candidate limits

The scan reports POV obituary kills, airborne rockets, multi-frag rail moments, and kill sequences. It uses demo event data; it does not judge aim quality, visibility, clutch context, or whether a moment looks good. Treat scan hits as candidates for visual review. A scan replaces `candidate_queue.csv`.

## Build

```powershell
go build -o demo-renderer.exe .
```

## Credits

- [Uber Demo Tools (UDT)](https://github.com/mightycow/uberdemotools) by its contributors provides demo parsing and cutting components. UDT is GPL-2.0; see `UDT_COPYING.txt` and `source/udt/COPYING.txt`.
- [WolfcamQL](https://github.com/brugal/wolfcamql) by its contributors provides the demo playback and video rendering engine.
- [FFmpeg](https://ffmpeg.org/) encodes the rendered MP4 video.
- Quake Live demo format and game assets are © their respective owners; they are not included in this repository.

The Demo Renderer Go app is MIT licensed. Third-party components retain their own licenses; see `THIRD_PARTY_NOTICES.txt`.

The terminal uses progress bars during scanning, demo cutting, and rendering. Scan progress shows demos processed; the current Wolfcam render uses an animated activity bar because Wolfcam does not report frame progress.

Before rendering, choose a batch size (20, 50, 100, all remaining, or a custom count) and a preset: 1080p 30/60, 1440p (2K) 30/60, 4K UHD 30/60, or custom width/height/fps. Outputs and resume checkpoints are kept separately by preset.

The terminal menu uses [Charmbracelet Lip Gloss](https://github.com/charmbracelet/lipgloss) for its one-line hero, framed menu, and color styling.
