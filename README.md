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
  - [Keyboard Shortcuts](#keyboard-shortcuts)
- [Configuration](#configuration)
  - [Configuration Options](#configuration-options)
- [Star History](#star-history)
- [Contributing](#contributing)

## Overview

GopherTube is a tui based youtube client. It scrapes and parses the youtube website to get the metadate and uses [mpv](https://mpv.io/) to play videos. The ui is built on [fzf](https://github.com/junegunn/fzf), with thumbnail previews drawn by [chafa](https://hpjansson.org/chafa/), and is keyboard driven.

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
- Minimal terminal UI (fzf)
- Keyboard navigation (arrows, Enter, Tab, Esc)
- TOML config
- **Download videos** with quality selection ([yt-dlp](https://github.com/yt-dlp/yt-dlp))
- **Playlists**: search them, watch or listen to a whole playlist, browse its videos, or download it into its own folder
- **Downloads menu**: browse and play downloaded videos
- **Thumbnail preview** in downloads menu
- **Optional signed-in browsing**: Home, Subscriptions, Watch Later, Liked Videos and History from your own account, using an exported cookies file

## Who is this Project for?
- this project is for everyone who enjoys tuis,
- anyone who wants to watch videos while using low system resources. for example if you have an older or lowspec machine that struggles to run youtube in full web browser this app might help you cut down recourse usage.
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
- search something and mpv opens to play selected video.
- While a playlist plays, `<` and `>` in mpv skip between videos. In the downloads menu, picking a video from a playlist folder plays on from there.


---

## Configuration

Create `~/.config/gophertube/gophertube.toml`:

```toml
search_limit = 30
quality = "720p"            # default: 720p (any "<height>p", or Audio for audio only)
downloads_path = "/home/$USER/Videos/GopherTube"  # where to save downloads
theme = "Slate"                                   # default: Slate (Slate, Tokyo Night, Catppuccin Mocha, Gruvbox, Nord, Dracula, Rose Pine, Everforest)
fullscreen = true                                 # default: true; set to false for windowed mpv (tiling WMs)
cookies_file = "~/.config/gophertube/cookies.txt" # optional; enables the account feeds (see below)
mark_watched = false                              # optional; keep your YouTube history and resume positions in step with what you play
```

### Configuration Options

| Key             | Type   | Default                                   | Description                                  |
|------------------|--------|-------------------------------------------|----------------------------------------------|
| search_limit     | int    | 30                                        | Max results to fetch per page/load more.     |
| quality          | string | "720p"                                    | Preferred quality (`<height>p`) or `Audio` for audio-only. |
| downloads_path   | string | "$HOME/Videos/GopherTube"                | Directory to save downloads.                 |
| theme            | string | "Slate"                                   | Default application theme.                   |
| fullscreen       | bool   | true                                      | Start mpv in fullscreen for video playback. Set to `false` for tiling WMs. |
| cookies_file     | string | unset                                     | Netscape `cookies.txt` of a signed-in YouTube session. Also `--cookies-file` or `$GOPHERTUBE_COOKIES`. |
| cookies_from_browser | string | unset                                 | Browser to take the YouTube session from (`firefox`, `chrome`, `firefox:profile`...). Used instead of `cookies_file`. Also `--cookies-from-browser`. |
| mark_watched     | bool   | false                                     | Record what you play in your YouTube watch history, including how far you got (needs cookies). |

### Browsing your own account

GopherTube never asks for your password. To see your feeds, give it the cookies of a browser session:

1. Open a **private/incognito window**, sign in to YouTube, and export the cookies for `youtube.com` in Netscape format (for example with the "Get cookies.txt LOCALLY" or "cookies.txt" extension). Then close the window without signing out. YouTube rotates the cookies of a session that stays in use, so cookies exported from your everyday window stop working quickly.
2. Save the file somewhere private: `chmod 600 ~/.config/gophertube/cookies.txt`. Anyone who can read it can use your account.
3. Set `cookies_file` in the config.

The main menu then shows **Home**, **Subscriptions**, **Watch Later**, **Liked Videos** and **History**. Tab loads more, like in search. Playback and downloads use the same cookies, so members-only and age-restricted videos work. Search stays anonymous, and the cookies are only sent to YouTube (`www.youtube.com`, plus `s.youtube.com` for the history reports below).

Videos you had started on YouTube resume where you left off. With `mark_watched = true` it also works the other way: what you play is added to your watch history and your position is reported while mpv plays, so the website, the apps and GopherTube all continue from the same place. A video's action menu also gets **Like / remove like**.

Exported cookies expire. To never export by hand, set `cookies_from_browser = "firefox"` (or `chrome`, `brave`, `firefox:profile`... anything yt-dlp's `--cookies-from-browser` accepts) instead of `cookies_file`, and stay signed in to YouTube in that browser. GopherTube then copies the browser's youtube.com cookies to a file under `~/.cache/gophertube/` at startup, before each playback or download, and whenever a feed says you are not signed in.

If a feed says you are not signed in with `cookies_file`, the cookies have expired: export them again. Note that automated access with your account is against YouTube's terms of service, so use this at your own risk.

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
