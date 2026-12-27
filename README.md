# Demo Renderer

A Windows terminal app that scans Quake Live `.dm_91` demos for frag candidates and renders selected clips through WolfcamQL. Render checkpoints let interrupted batches resume later.

![Demo Renderer full-screen menu](screenshots/demo-renderer-menu.png)

## Interface

The full-screen menu uses the arrow keys or `j`/`k` to move, Enter to open an option, and `q` to quit. It is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss).

The menu offers:

1. **Scan demos** — choose multi-kill sequences, airborne rocket kills, multi-frag rail moments, or every POV kill.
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

## Progress and resuming

Scanning now uses a centered Bubble Tea screen with a live Charmbracelet Bubbles progress bar. Queue progress uses the same component. Demo cutting uses an animated loading bar, and the render bar compares FFmpeg frame counts with the requested duration. Elapsed time includes loading and encoding. The batch pauses on encoder errors or two minutes without new frames or file growth. Older installations should update `ffmpeg_dir` if it points to the 2013 Wolf Whisperer encoder. Press Ctrl+C to stop a render batch. Completed clips stay checkpointed in `state.json`.

## Candidate limits

The scan reports POV obituary kills, airborne rockets, multi-frag rail moments, and kill sequences. It uses demo event data; it does not judge aim quality, visibility, clutch context, or whether a moment looks good. Treat scan hits as candidates for visual review. A scan replaces `candidate_queue.csv`.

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




