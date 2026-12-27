# Demo Renderer

A Windows terminal app that scans Quake Live `.dm_91` demos for event based frag candidates and renders selected clips through WolfcamQL. It keeps a local completion checkpoint so interrupted batches resume at the next unfinished clip.

## Start

Run `demo-renderer.exe`. The menu offers:

1. **Scan demos** — select multi kill sequences, airborne rocket kills, multi frag rail moments, or every POV kill.
2. **Render clips** — cuts each queued time range, saves the cut demo under `candidate_demos`, then renders an MP4 under `rendered`.
3. **Queue and render status** — see completed and remaining counts.
4. **Open folders** — open candidate, rendered, and log folders.
5. **Edit settings** — open `config.json` in Notepad and reload it.

Press Ctrl+C to stop the current batch. Completed clips remain checkpointed in `state.json`; start Render Clips again to continue. `candidate_queue.csv` is editable and can also be replaced with another queue using the documented columns.

## Prerequisites

- Windows 10 or 11.
- Quake Live demo files, normally `.dm_91`.
- WolfcamQL installed. Default executable path is `E:\Wolf Whisperer\WolfcamQL\wolfcamql.exe`.
- FFmpeg available in the configured `ffmpeg_dir` or on PATH. The Wolfcam video pipe uses FFmpeg to encode H.264 MP4.
- The packaged UDT scanner and cutter are in `tools`. Their UDT license notice is in `UDT_COPYING.txt`.
- Go is only required if building from source; it is not required to run the executable.

Edit `config.json` if your paths differ. The default output is 2560×1440 at 60 fps, H.264 CRF 18. Wolfcam runs hidden with audio device output disabled. Render progress is shown in the terminal.

## Candidate limits

The scan reports POV obituary kills, airborne rockets, multi frag rail moments, and kill sequences. It uses demo event data; it does not judge aim quality, visibility, clutch context, or whether a moment looks good. Treat scan hits as candidates for visual review. A scan replaces `candidate_queue.csv`; back it up first if you have edited it.

## Build

```powershell
go build -o demo-renderer.exe .
```

The repository includes `go.mod`, app source, config, queue, and the UDT command line tools.

The source folder includes the custom scanner source and UDT DLL source files used to build the bundled scanner. See UDT_COPYING.txt for the upstream license.

config.json and candidate_queue.csv are local files and are excluded from Git. On first run, the app creates a local config from the built-in defaults; edit it in the menu if your paths differ. Choose Scan to build a local queue.
