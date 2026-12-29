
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


<p align="left">
 <a href="https://www.star-history.com/krishnassh/gophertube">
  <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/badge?repo=krishnassh/gophertube&type=trending&theme=dark" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/badge?repo=krishnassh/gophertube&type=trending" />
   <img alt="GitHub Trending Repository of the Day" src="https://api.star-history.com/badge?repo=krishnassh/gophertube&type=trending" />
  </picture>
 </a>
</p>

A fast terminal YouTube client: search, watch and listen, with [mpv](https://mpv.io/) playing the video. [yt-dlp](https://github.com/yt-dlp/yt-dlp) handles downloads and is the fallback when a lookup fails.


---

## Table of Contents

- [Overview](#overview)
- [Features](#features)
- [Who is this Project for?](#who-is-this-project-for)
- [Prerequisites](#prerequisites)
- [Installation](#installation)
  - [One-liner](#one-liner)
  - [Arch Linux](#arch-linux)
  - [Nix](#nix)
  - [From source](#from-source)
- [Usage](#usage)
  - [Keyboard Shortcuts](#keyboard-shortcuts)
- [Configuration](#configuration)
  - [Configuration Options](#configuration-options)
- [Star History](#star-history)
- [Roadmap](#roadmap)
- [Contributing](#contributing)
- [Donations](#donations)
- [License](#license)

## Overview

GopherTube is a terminal YouTube client. It reads YouTube directly (no API key, no account) and hands the stream to [mpv](https://mpv.io/). The interface is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). Video lists use [fzf](https://github.com/junegunn/fzf) with thumbnails drawn by [chafa](https://hpjansson.org/chafa/), and thumbnails are sharp pictures on terminals that support sixel. It works from the keyboard and the mouse.



https://github.com/user-attachments/assets/30ca9248-863f-4e79-805f-53152aa992c0




**Screenshots**

<p align="left">
  <img src="assets/menu.png" alt="Main menu" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>main menu</em>
  <img src="assets/search.png" alt="Search suggestions while typing" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>search suggestions as you type</em>
  <img src="assets/results.png" alt="Search results with a thumbnail preview" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>results with a thumbnail preview</em>
  <img src="assets/playback-video.png" alt="Playback screen with description, thumbnail and sound bars" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>playback: description, thumbnail and sound bars beside mpv</em>
  <img src="assets/music.png" alt="Music player: listening to a song with its cover and sound bars" style="width:100%;max-width:900px;min-width:300px;" />
  <br><em>listening: the song's cover and sound bars</em>
</p>


## Features

- **Fast playback.** Press Enter and the video usually starts in about a second. Seeks and quality changes take under a second, with no stalling.
- **Search YouTube** with live suggestions, no API key needed
- **Search and play playlists**: watch or listen to a whole playlist, browse its videos, or download it into its own folder
- **Open a channel** from any video and browse its videos
- **Quality menu**: pick a quality before you play (default 1080p), and change it while the video plays
- **Playback screen**: description, thumbnail or channel picture, volume, progress and optional [cava](https://github.com/karlstav/cava) sound bars, with all the keys listed at the bottom
- **Download videos** with quality selection ([yt-dlp](https://github.com/yt-dlp/yt-dlp)), and a downloads menu to browse and play them
- **Settings inside the app** for theme, quality, country, search results, downloads folder, fullscreen, cava and VP9, all editable with the keyboard or a click
- **11 themes**
- Keyboard and mouse navigation
- TOML config

## Who is this Project for?
- everyone who enjoys TUIs,
- anyone who wants to watch videos while using low system resources. For example, if you have an older or low-spec machine that struggles to run YouTube in a full web browser, this app might help you cut down resource usage.

---

## Prerequisites

- [Go 1.26+](https://go.dev/dl/) (only to build from source)
- [fzf](https://github.com/junegunn/fzf) (video lists)
- [chafa](https://hpjansson.org/chafa/) (thumbnails and pictures, with `awk` for Kitty image spacing)
- [mpv](https://mpv.io/) (media player; 0.39 or newer for the in-player quality menu)
- [yt-dlp](https://github.com/yt-dlp/yt-dlp) (downloads, and the fallback when a lookup fails)
- [ffmpeg](https://ffmpeg.org/) (optional, merges video and audio when downloading)
- [cava](https://github.com/karlstav/cava) (optional, sound bars while playing; nothing shows if it is missing)

Terminals that support sixel (foot, WezTerm, mlterm) show thumbnails as sharp pictures. Other terminals get a text rendering through chafa.

---

## Installation

The AUR and Nix packages pull in the dependencies for you. Otherwise install them first:

- [fzf](https://github.com/junegunn/fzf#installation)
- [chafa](https://hpjansson.org/chafa/download/)
- [mpv](https://mpv.io/installation/)
- [yt-dlp](https://github.com/yt-dlp/yt-dlp/wiki/Installation)

### One-liner

```bash
curl -sSL https://raw.githubusercontent.com/KrishnaSSH/GopherTube/main/install.sh | bash
```

### Arch Linux

```bash
yay -S gophertube
```

```bash
yay -S gophertube-bin
```

The binary package (`gophertube-bin`) is not maintained by me. Contact its maintainer for issues.

### Nix

```bash
nix run github:KrishnaSSH/GopherTube
```

### From source

```bash
git clone https://github.com/KrishnaSSH/GopherTube
cd GopherTube
make
sudo make install   # installs to /usr/local, or set PREFIX=
```

---

## Usage

Start the app with `gophertube`. Pick Search YouTube, Search Playlists, Search Downloads, Settings or Quit from the menu.

Search, choose a video, pick a quality, and the playback screen opens with mpv. The playback screen shows the description while you watch and the channel's picture while you listen (needs chafa). Sound bars appear once the video has launched, if cava is installed. Menus and lists also take the mouse: click a row to pick it, scroll with the wheel. Every setting in the config file can be changed from Settings the same way.

While a playlist plays, `<` and `>` skip between videos. In the downloads menu, picking a video from a playlist folder plays on from there.

### Keyboard Shortcuts

**Menus and lists**

| Key | Action |
|---|---|
| `↑` `↓` or `j` `k` | Move |
| `Enter` | Choose |
| `Tab` | Complete a suggestion, or load more results |
| `Esc` | Go back |
| `Ctrl+C` | Quit |

**Playback screen**

| Key | Action |
|---|---|
| `Space` or `p` | Pause |
| `←` `→` | Seek 5 seconds |
| `9` `0` | Volume down, up |
| `m` | Mute |
| `-` `+` | Lower, raise the quality |
| `h` | Pick a quality from a list (mpv 0.39 or newer) |
| `<` `>` | Previous, next video in a playlist |
| `↑` `↓` `PgUp` `PgDn` | Scroll the description |
| `q` or `Esc` | Quit playback |

mpv's own keys work in its window. To rebind the quality keys in mpv's `input.conf`, use `script-binding gophertube/quality-down`, `quality-up` and `quality-menu`.

---

## Configuration

Create `$XDG_CONFIG_HOME/gophertube/gophertube.toml` (usually `~/.config/gophertube/gophertube.toml`):

```toml
search_limit = 30
quality = "1080p"            # default: 1080p (any "<height>p", or Audio for audio only)
downloads_path = "/home/$USER/Videos/GopherTube"  # where to save downloads
# download_name = "%(uploader)s-%(upload_date)s-%(title)s"  # optional yt-dlp template, without extension
theme = "Slate"                                   # default: Slate (Slate, Tokyo Night, Catppuccin Mocha, Gruvbox, Nord, Dracula, Rose Pine, Everforest, One Dark, Solarized Dark, Kanagawa)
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
| download_name    | string | empty                                     | Optional yt-dlp filename template without extension. Include `%(playlist_index)s` to number playlist entries. |
| downloads_path   | string | "$HOME/Videos/GopherTube"                | Directory to save downloads.                 |
| theme            | string | "Slate"                                   | Application theme (11 to choose from).       |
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

## Roadmap

The goal is to grow GopherTube from a search-and-play tool into a complete YouTube client for the terminal. These are the big pieces. None of them is started, so if one interests you, pick it up: open an issue to say you're on it, then send a PR.

- [ ] **Offline recommendations.** A small machine-learning model that suggests videos and runs natively on your machine, with no account and no network calls for the suggestions.
- [ ] **Local subscriptions and feeds.** A local database of the channels you follow and a feed built from them, with no Google account involved.
- [ ] **A NewPipe-style experience.** Subscriptions, history, playlists and watch-later kept locally.
- [ ] **YouTube Music.** A music client for YouTube Music, with albums, artists and queues.
- [ ] **Comments.** Read the comments on a video.
- [ ] **More to come.** Ideas are welcome in the issues.

---

## Contributing

PRs and issues welcome.

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

---

## Donations

GopherTube is free. If it saves you time and you'd like to chip in:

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
  <tr>
    <td><img src="https://img.shields.io/badge/SOL-donate-9945FF?style=for-the-badge&logo=solana&logoColor=white" alt="SOL" /></td>
    <td><code>6SJPaYWF9TpSGBiWngGNNV88inFox27ii9LGY8EBEBeJ</code></td>
  </tr>
</table>

### 🪙 Pump.fun GTUBE Coin

**CA:** `Dtq69sS8jH66NotpbwaGvFQpSG1qtCMG6QpBrC4Jpump`

[![Pump.fun](https://img.shields.io/badge/Pump.fun-View%20Coin-00D18C?style=for-the-badge)](https://pump.fun/coin/Dtq69sS8jH66NotpbwaGvFQpSG1qtCMG6QpBrC4Jpump)

---

## License

[![GPL v3](https://www.gnu.org/graphics/gplv3-127x51.png)](LICENSE)
