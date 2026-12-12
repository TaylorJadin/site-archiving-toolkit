# Site Archiving Toolkit

## What is this thing?

The Site Archiving Toolkit allows you to quickly and easily make web archives of websites. It crawls sites using [Browsertrix Crawler](https://github.com/webrecorder/browsertrix-crawler) (from the [Webrecorder](https://webrecorder.net) project) in Docker, with a friendly terminal app to queue sites, watch their progress, and browse the results. Each archive comes with a [ReplayWeb.page](https://replayweb.page) viewer, so it can be browsed like the original site.

Check out this video to see what it does and how to use it:

[Site Archiving Toolkit - reclaim.tv](https://archive.reclaim.tv/w/qYeNBzUdDWDxWi8pFSLNB1)

Check out this example to see the types of archives it makes:

[archiving.ca.reclaim.cloud](https://archiving.ca.reclaim.cloud/)

These archives are zipped and easy to download, where they can be placed on just about any web server and made public! Here's an example of one in use:

[digciz.jadin.me](https://digciz.jadin.me)

### Features

- Crawl an entire site / domain for offline browsing, preservation, or whatever other purpose
- A single download for Linux, macOS, and Windows. The only other thing you need is Docker
- Queue up as many sites as you like, then watch live progress and logs
- Crawls keep running in the background after they've started, even if you close the app or your terminal
- Preview archived sites using a built-in local web server
- Automatically creates zip files for easy download/upload
- Change crawl settings in the app, or in the `.env` file it creates. Delete the file to return to the defaults!

## How do I use it?

### Install

1. Install [Docker Desktop](https://www.docker.com/products/docker-desktop/) (or Docker Engine on Linux) and make sure it's running.
2. Download the zip for your computer from the [releases page](https://github.com/TaylorJadin/site-archiving-toolkit/releases):
   - **macOS**: `macos-arm64` for Apple silicon (M1 and newer), `macos-amd64` for Intel Macs
   - **Windows**: `windows-amd64` for most PCs, `windows-arm64` for ARM-based PCs
   - **Linux**: `linux-amd64` for most computers and servers, `linux-arm64` for ARM servers and Raspberry Pis
3. Unzip it and put the `site-archiving-toolkit` folder somewhere convenient, like your Documents folder.

The toolkit keeps its settings (`.env`) and crawls in the folder you run it from, so it's easiest to run it from inside that folder. You can also double-click `site-archiving-toolkit` to open it:

- **Windows** uses the folder the app is in.
- **macOS** opens it in a Terminal window that starts in your home folder, so to keep your home folder tidy the toolkit uses `Documents/site-archiving-toolkit` instead. macOS may ask whether Terminal and Docker can use your Documents folder; choose Allow.

**macOS**: the app isn't signed yet, so the first time you open it macOS may refuse. Run `xattr -d com.apple.quarantine site-archiving-toolkit` in the folder, or allow it in System Settings → Privacy & Security.

If you'd rather install it once and use it for several projects, put the binary somewhere on your `PATH` (like `/usr/local/bin`) and run it from a folder for each project:

```bash
mkdir -p ~/Documents/my-project
cd ~/Documents/my-project
site-archiving-toolkit
```

### Run it

Open the Terminal on macOS or Linux, or PowerShell (or Windows Terminal) on Windows, go to the folder and start the app:

```bash
cd ~/Documents/site-archiving-toolkit
./site-archiving-toolkit
```

On Windows that's `.\site-archiving-toolkit.exe`.

The first time it runs, the toolkit creates a `.env` settings file with the default settings. The first crawl also takes a few extra minutes while Docker downloads Browsertrix Crawler and sets up the crawler.

The app has one screen. At the top is a box for adding sites: type or paste one or more URLs (separated by spaces or new lines; <kbd>alt</kbd>+<kbd>enter</kbd> starts a new line) and press <kbd>enter</kbd> to add them to the queue. The box has the keyboard when the app opens. Press <kbd>esc</kbd> (or <kbd>↓</kbd>) to go to the list below it, and <kbd>a</kbd> to get back to the box.

The list shows the site being crawled, with its progress, then the sites waiting in the queue, then your finished crawls. Move through it with the arrow keys. Press <kbd>enter</kbd> to see the selected crawl's log, and <kbd>x</kbd> to:

| Selected | <kbd>x</kbd> |
| --- | --- |
| The site being crawled | stops crawling it (the queue then moves on) |
| A site in the queue | removes it from the queue (<kbd>c</kbd> clears the whole queue) |
| A finished crawl | deletes it |

The app asks before stopping or deleting anything. To view an archive in your browser, press <kbd>s</kbd> to start the preview server, then select the crawl: the bottom of the screen shows a link to it. Press <kbd>s</kbd> again to stop the server. Press <kbd>,</kbd> to change the settings and <kbd>q</kbd> to quit. Crawls keep going after you quit; open the app again any time to check on them.

### Command line

Everything can also be done without the app, which is handy on servers or in scripts:

```bash
./site-archiving-toolkit archive https://url.com https://anotherurl.com  # queue sites and start crawling
./site-archiving-toolkit status                                          # what's being crawled
./site-archiving-toolkit stop                                            # stop crawling and clear the queue
./site-archiving-toolkit server start                                    # preview crawls at http://localhost
./site-archiving-toolkit server stop
./site-archiving-toolkit update                                          # update to the newest Browsertrix Crawler
```

Add `--dir /path/to/folder` before the command to keep the settings and crawls somewhere other than the current folder.

### Previewing and downloading your archived sites

Each crawl is saved in the `crawls` folder, named after the time it started and the site's URL. A crawl that is still running, was stopped, or failed starts with `INCOMPLETE-`.

```
crawls/2026-12-10T145342-example.com/
├── webrecorder/                                   the web archive (WACZ) with a ReplayWeb.page viewer
├── webrecorder-example.com-2026-12-10T145342.zip  the same thing, zipped
└── webrecorder.log                                the crawl log
```

The preview server (press <kbd>s</kbd> in the app, or run `server start`) serves the crawls folder at <http://localhost>. Each archive is at `http://localhost/<crawl folder>/webrecorder/`. To publish an archive, unzip the zip onto just about any web server.

### Settings

Settings live in the `.env` file next to your crawls. Edit them in the app (press <kbd>,</kbd>) or in any text editor; each one is explained in the file. Delete the file to go back to the defaults.

| Setting | Default | What it does |
| --- | --- | --- |
| `BROWSERTRIX_ARGS` | `--workers 4 --text` | [Browsertrix Crawler options](https://crawler.docs.browsertrix.com/user-guide/cli-options/) |
| `CREATE_ZIP` | `true` | Zip each web archive |
| `REDIRECT_TEMPLATE` | `false` | Add `redirect.php` and `.htaccess` files that send missing pages into the archive when it's at the root of an Apache server |
| `SKIP_EXISTING_CRAWLS` | `false` | Skip sites that already have a completed crawl |
| `CRAWLS_DIR` | `crawls` | Where crawls are saved |
| `SERVER_PORT` | `80` | Port for the preview server |
| `BROWSERTRIX_IMAGE` | `webrecorder/browsertrix-crawler:latest` | Browsertrix Crawler version to use |

Each queued site keeps the settings it was queued with, so changes apply to sites you queue afterwards.

### Upgrading from the script version

Put the new app in the folder you used before. If there's an `archive.ini`, its Browsertrix settings are copied into the new `.env` file the first time the app runs, and your existing crawls show up in the list of finished crawls.

The new version only makes web archives. HTTrack copies made by the script version stay in their crawl folders, but the app can't open them.

## How it works

The app talks to Docker through the `docker` command. Everything else it needs is built into the app: when you first queue a site, it builds a crawler image based on Browsertrix Crawler with the toolkit's queue runner added. A container from that image works through the queue (kept in the `.toolkit` folder) one site at a time. Because the crawling happens in that container, it carries on when the app is closed.

## Building from source

You'll need [Go](https://go.dev/dl/) 1.26 or newer. Common tasks are in the Makefile (run `make help` to list them):

| Command | What it does |
| --- | --- |
| `make` | Build the app for this computer into `dist/` |
| `make run` | Run the app without building it first. Pass arguments with `ARGS`, e.g. `make run ARGS="archive https://example.com"` |
| `make check` | Check formatting, then vet and test. Run this before committing |
| `make release VERSION=v2.0.0` | Build release zips for every platform, plus `checksums.txt`, into `dist/` |
| `make install` | Install the app into your Go bin folder |

On Windows, where `make` usually isn't installed, use `go build .` and `go test ./...` directly.
