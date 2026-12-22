<div align="left">
  <img src="assets/logo.png" alt="GopherTube Logo" width="200" />
</div>

# GopherTube
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://golang.org/dl/)
[![License](https://img.shields.io/badge/License-GPLv3-blue)](https://www.gnu.org/licenses/gpl-3.0)
[![Platform](https://img.shields.io/badge/Platform-Linux%20%7C%20macOS-lightgrey)](https://github.com/KrishnaSSH/GopherTube)

[![Release](https://img.shields.io/github/v/release/KrishnaSSH/GopherTube)](https://github.com/KrishnaSSH/GopherTube/releases)
[![Downloads](https://img.shields.io/github/downloads/KrishnaSSH/GopherTube/total)](https://github.com/KrishnaSSH/GopherTube/releases)
[![Stars](https://img.shields.io/github/stars/KrishnaSSH/GopherTube)](https://github.com/KrishnaSSH/GopherTube/stargazers)

<p align="left">
  <a href="https://discord.gg/TqYvzbGJzb">
    <img src="https://img.shields.io/badge/Join%20Discord-Click%20Here-5865F2?logo=discord" />
  </a>
</p>

A simple terminal YouTube client for searching and watching videos using [yt-dlp](https://github.com/yt-dlp/yt-dlp) and [mpv](https://mpv.io/).


---

## Table of Contents

- [Overview](#overview)
- [Features](#features)
- [Who is this Project for?](#who-is-this-project-for)
- [Prerequisites](#prerequisites)
- [Installation](#installation)
  - [Quick Install](#installation)
  - [Manual Installation](#installation)
- [Usage](#usage)
- [Configuration](#configuration)
  - [Configuration Options](#configuration-options)
- [Star History](#star-history)
- [Contributing](#contributing)

## Overview

GopherTube is a tui based youtube client. It scrapes and parses the youtube website to get the metadata and uses [mpv](https://mpv.io/) to play videos. The ui is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), with thumbnail previews drawn by [chafa](https://hpjansson.org/chafa/), and is keyboard driven.

<p align="left">
  <img src="assets/demo.gif" alt="GopherTube demo" style="width:100%;max-width:900px;min-width:300px;" />
</p>

**Screenshots**

<p align="left">
  <img src="assets/demo1.png" alt="Main menu" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>main menu</em>
  <img src="assets/demo2.png" alt="Searching for videos" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>searching for videos</em>
  <img src="assets/demo3.png" alt="Video plays in mpv" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>video plays in mpv</em>
</p>


## Features

- **Fast YouTube search** (scrapes YouTube directly, no API key needed)
- Play videos with [mpv](https://mpv.io/)
- Minimal terminal UI (Bubble Tea)
- Keyboard navigation (arrows, Enter, Tab, Esc)
- TOML config
- **Download videos** with quality selection ([yt-dlp](https://github.com/yt-dlp/yt-dlp))
- **Playlists**: search them, watch or listen to a whole playlist, browse its videos, or download it into its own folder
- **Downloads menu**: browse and play downloaded videos
- **Thumbnail preview** in downloads menu

## Who is this Project for?
- this project is for everyone who enjoys tuis,
- anyone who wants to watch videos while using low system resources. for example if you have an older or lowspec machine that struggles to run youtube in full web browser this app might help you cut down resource usage.
---

## Prerequisites

- [Go 1.26+](https://go.dev/dl/) (only to build from source)
- [fzf](https://github.com/junegunn/fzf) (menus and result lists)
- [chafa](https://hpjansson.org/chafa/) (thumbnail previews, with `awk` for Kitty image spacing)
- [mpv](https://mpv.io/) (media player)
- [yt-dlp](https://github.com/yt-dlp/yt-dlp) (YouTube downloader)
- [ffmpeg](https://ffmpeg.org/) (optional, merges video and audio when downloading)




---

## Installation

This assumes you have fzf, chafa, mpv and yt-dlp installed in your system (the AUR and Nix packages pull them in for you). If not, refer to these to install them first.

[fzf installation](https://github.com/junegunn/fzf#installation)
[chafa installation](https://hpjansson.org/chafa/download/)

[mpv installation](https://mpv.io/installation/)
[yt-dlp installation](https://github.com/yt-dlp/yt-dlp/wiki/Installation)

## One liner:
```bash
curl -sSL https://raw.githubusercontent.com/KrishnaSSH/GopherTube/main/install.sh | bash
```

## Arch linux
``` bash
yay -S gophertube
```
```bash
yay -S gophertube-bin
```

## Nix
```bash
nix run github:KrishnaSSH/GopherTube
```

* the binary version of this package is not maintained by me contact the maintainer for issues

---

## Usage

- Start the app: `gophertube`
- Select between Search Youtube, Search Playlists, Search Downloads, Settings, Quit. and press enter.
- Use up down keys or j/k to move, Enter to play, Tab to load more, Esc to go back and ctrl-c to close
- The menus and lists also take the mouse: click a row to pick it, scroll with the wheel. Every setting in the config file can be changed from Settings the same way.
- search something and mpv opens to play selected video.
- While a playlist plays, `<` and `>` in mpv skip between videos. In the downloads menu, picking a video from a playlist folder plays on from there.
- The playback screen shows the video's description while you watch (`↑`/`↓`/`PgUp`/`PgDn` scroll it) and the channel's picture while you listen (needs chafa). It also takes `space` pause, `←`/`→` seek, `9`/`0` volume and `q` quit; mpv's own keys work in its window.
- While a video plays, press `-` or `+` to lower or raise the quality, or `h` to pick from a list (mpv 0.39 or newer). Rebind them in mpv's `input.conf` with `script-binding gophertube/quality-down`, `quality-up` and `quality-menu`.


---

## Configuration

Create `~/.config/gophertube/gophertube.toml`:

```toml
search_limit = 30
quality = "1080p"            # default: 1080p (any "<height>p", or Audio for audio only)
downloads_path = "/home/$USER/Videos/GopherTube"  # where to save downloads
theme = "Slate"                                   # default: Slate (Slate, Tokyo Night, Catppuccin Mocha, Gruvbox, Nord, Dracula, Rose Pine, Everforest)
fullscreen = true                                 # default: true; set to false for windowed mpv (tiling WMs)
country = "US"                                    # default: US; two-letter region for search results and availability (also in Settings)
cava = true                                       # default: true; show cava sound bars while playing (does nothing if cava is not installed)
vp9 = true                                        # default: true; use VP9 where it is much smaller than h264 (quicker seeks); false keeps h264
```

### Configuration Options

| Key             | Type   | Default                                   | Description                                  |
|------------------|--------|-------------------------------------------|----------------------------------------------|
| search_limit     | int    | 30                                        | Max results to fetch per page/load more.     |
| quality          | string | "1080p"                                    | Preferred quality (`<height>p`) or `Audio` for audio-only. |
| downloads_path   | string | "$HOME/Videos/GopherTube"                | Directory to save downloads.                 |
| theme            | string | "Slate"                                   | Default application theme.                   |
| fullscreen       | bool   | true                                      | Start mpv in fullscreen for video playback. Set to `false` for tiling WMs. |
| country          | string | "US"                                      | Region YouTube shows (search results, suggestions, availability). Also in Settings. |
| cava             | bool   | true                                      | Show cava sound bars while playing. Does nothing if cava is not installed. Also in Settings. |
| vp9              | bool   | true                                      | Pick VP9 over h264 where it is under half the size (1080p and up), for quicker seeks and buffering. Set to `false` if your GPU can't decode VP9 in hardware. Also in Settings. |

---




## Star History

<a href="https://www.star-history.com/#KrishnaSSH/GopherTube&Timeline">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=KrishnaSSH/GopherTube&type=Timeline&theme=dark" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=KrishnaSSH/GopherTube&type=Timeline" />
   <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=KrishnaSSH/GopherTube&type=Timeline" />
 </picture>
</a>

---

<!-- Donation Box -->
<div align="left">
  <h3>💖 Support GopherTube</h3>
  <p>If you find this project useful, consider supporting its development with crypto:</p>
  <table>
    <tr>
      <td><img src="https://img.shields.io/badge/BTC-donate-orange?style=for-the-badge&logo=bitcoin&logoColor=white" alt="BTC" /></td>
      <td><code>bc1q78ymwmf33vr33ly8rpej7cqvr6cljjcdjf3g6p</code></td>
    </tr>
    <tr>
      <td><img src="https://img.shields.io/badge/LTC-donate-blue?style=for-the-badge&logo=litecoin&logoColor=white" alt="LTC" /></td>
      <td><code>ltc1qsfp4mdwwk3nppj278ayphqmkyf90xvysxp3des</code></td>
    </tr>
    <tr>
      <td><img src="https://img.shields.io/badge/ETH-donate-purple?style=for-the-badge&logo=ethereum&logoColor=white" alt="ETH" /></td>
      <td><code>0x6f786f482DDa360679791D90B7C8337655dC2199</code></td>
    </tr>
  </table>
</div>

## License

[![GPL v3](https://www.gnu.org/graphics/gplv3-127x51.png)](LICENSE)


---

## Contributing

PRs and issues welcome. 

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines. 

---

### 🪙 Pump.fun GTUBE Coin

**CA:** `Dtq69sS8jH66NotpbwaGvFQpSG1qtCMG6QpBrC4Jpump`

[![Pump.fun](https://img.shields.io/badge/Pump.fun-View%20Coin-00D18C?style=for-the-badge)](https://pump.fun/coin/Dtq69sS8jH66NotpbwaGvFQpSG1qtCMG6QpBrC4Jpump)

