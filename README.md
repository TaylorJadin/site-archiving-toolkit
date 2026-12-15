# Site Archiving Toolkit

## What is this thing?

The Site Archiving Toolkit allows you to quickly and easily make web archives of websites. It crawls sites using [Browsertrix Crawler](https://github.com/webrecorder/browsertrix-crawler) (from the [Webrecorder](https://webrecorder.net) project) in Docker, with a friendly terminal app to queue sites, watch their progress, and browse the results. Each archive comes with a [ReplayWeb.page](https://replayweb.page) viewer, so it can be browsed like the original site.

Check out this video to see what it does and how to use it:

[Site Archiving Toolkit - reclaim.tv](https://archive.reclaim.tv/w/qYeNBzUdDWDxWi8pFSLNB1)

Check out this example to see the types of archives it makes:

[archiving.ca.reclaim.cloud](https://archiving.ca.reclaim.cloud/)

Each archive can be downloaded as a zip file and placed on just about any web server to make it public! Here's an example of one in use:

[digciz.jadin.me](https://digciz.jadin.me)

### Features

- Crawl an entire site / domain for offline browsing, preservation, or whatever other purpose
- A single download for Linux, macOS, and Windows. The only other thing you need is Docker
- Queue up as many sites as you like, then watch live progress and logs
- Crawls keep running in the background after they've started, even if you close the app or your terminal
- View your archives in a browser, or download them as zip files, from a built-in web server, with an optional password. Serve every archive with a page that lists them, or just one
- Use it with the keyboard or the mouse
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

The app has one screen. At the top is a box for adding sites: type or paste one or more URLs (separated by spaces or new lines; <kbd>shift</kbd>+<kbd>enter</kbd> starts a new line, or <kbd>alt</kbd>+<kbd>enter</kbd> in terminals that can't tell <kbd>shift</kbd>+<kbd>enter</kbd> from <kbd>enter</kbd>) and press <kbd>enter</kbd> to add them to the queue. The box has the keyboard when the app opens. <kbd>esc</kbd> goes back and forth between the box and the list below it.

The list shows the **Queue** (the site being crawled, with its progress, then the sites waiting), then the web server, then your finished crawls. Move through it with the arrow keys (or <kbd>j</kbd> and <kbd>k</kbd>). Like [ncdu](https://dev.yorhel.nl/ncdu), <kbd>→</kbd> (or <kbd>l</kbd>, or <kbd>enter</kbd>) opens the selected crawl and <kbd>←</kbd> (or <kbd>h</kbd>, or <kbd>esc</kbd>) goes back. The web server's line says **Server status: up** or **down**, and <kbd>enter</kbd> there starts or stops it. While it's up, the line under it says what it's serving, with the links to it: <kbd>enter</kbd> there serves every archive instead of just one, or stops the server if it's serving them all (see [below](#viewing-and-downloading-your-archived-sites)). Press <kbd>d</kbd>, <kbd>delete</kbd> or <kbd>backspace</kbd> to:

| Selected | <kbd>d</kbd> |
| --- | --- |
| The site being crawled | stops crawling it (the queue then moves on) |
| A site in the queue | removes it from the queue |
| A finished crawl | deletes it |

Press <kbd>x</kbd> to clear the whole queue: the sites waiting are removed and the site being crawled is stopped.

Opening a crawl shows where it's saved and its log. For a finished crawl, **Serve archive** (<kbd>enter</kbd>) has the web server serve just that archive (instead of every archive, or another one), and shows a link to view it in your browser and one to download it as a zip file. Click a link to open it, or press <kbd>c</kbd> (or <kbd>z</kbd> for the zip file) to copy it. The app never opens your browser by itself.

The buttons under the title show what you can do at any moment, with the key for each: going back (<kbd>esc</kbd>), <kbd>enter</kbd> and the rest on the left, and **Settings** (<kbd>s</kbd>) and **Quit** (<kbd>q</kbd>) on the right. In a narrow window they take more than one row. Under them is a line for messages, such as what the app is busy with. You can click the buttons, click the app's name at the top to go back to the list, click a crawl to select it (click it again to open it), click the box to add sites, and scroll with the mouse wheel. To select text in the terminal while the app is open, hold <kbd>shift</kbd> as you drag (on a Mac, <kbd>option</kbd> or <kbd>fn</kbd>, depending on your terminal).

The app asks before starting or stopping the web server, and before stopping or deleting anything. On the list, <kbd>c</kbd> copies the link to the selected archive (or to what the server is serving) while the server serves it, and <kbd>z</kbd> the link to its zip file; they have no buttons. <kbd>s</kbd> changes the settings and <kbd>q</kbd> quits from any screen (while you're typing, <kbd>ctrl</kbd>+<kbd>c</kbd> quits). Crawls keep going after you quit; open the app again any time to check on them. Press <kbd>?</kbd> to see every keyboard shortcut, including vim-style ones.

### Command line

Everything can also be done without the app, which is handy on servers or in scripts:

```bash
./site-archiving-toolkit archive https://url.com https://anotherurl.com  # queue sites and start crawling
./site-archiving-toolkit status                                          # what's being crawled
./site-archiving-toolkit stop                                            # stop crawling and clear the queue
./site-archiving-toolkit server start                                    # serve every archive, to view or download in a browser
./site-archiving-toolkit server stop
./site-archiving-toolkit update                                          # update to the newest Browsertrix Crawler
```

Add `--dir /path/to/folder` before the command to keep the settings and crawls somewhere other than the current folder.

### Viewing and downloading your archived sites

Each crawl is saved in the `crawls` folder, named after the time it started in seconds since 1970 ([Unix time](https://en.wikipedia.org/wiki/Unix_time)) and the URL, like `1797285108-example.com-blog` for `https://example.com/blog/`. A crawl that is still running, was stopped, or failed starts with `INCOMPLETE-`. The app and the server show each crawl by its exact URL, which is kept in the folder's hidden `.crawl-url` file.

```
crawls/1797285108-example.com-blog/
├── example.com-blog-1797285108.wacz   the web archive
├── index.html                          a ReplayWeb.page viewer for it
├── replay/                             ReplayWeb.page itself
├── webrecorder.log                     the crawl log
└── .crawl-url                          the URL that was crawled
```

(Earlier versions wrote the time as a date, like `2026-12-10T145342-example.com`, and kept everything but the log in a `webrecorder` folder. Those crawls still work, and the app moves their files out of `webrecorder` folders the first time it runs. If they have a `webrecorder-….zip` file from the earlier versions, you can delete it: zip files are now made when you download them.)

The toolkit's web server ([Caddy](https://caddyserver.com), in Docker) serves your archives at `http://localhost/` (or the port and address you set). The app's list shows what it's serving, with the links to it, just above your finished crawls. It does one of two things:

- **Serve every archive**: select **Server status: down** on the list and press <kbd>enter</kbd> (or run `server start`). Its link shows a page listing every finished crawl by its URL. Click one to view it, or click **Download zip**. The settings can change the page's title and hide its zip buttons, how many archives there are, their sizes, or when they were crawled.
- **Serve one archive**: open a crawl and press <kbd>enter</kbd>. The link goes straight to that archive, and the others aren't there. The list marks the archive being served.

Each archive is at `http://localhost/1797285108-example.com-blog/` (named after its folder), and downloads as a zip file (with its log) from the same address with `.zip` on the end instead of the last `/`. The zip file is made as it downloads, so it doesn't take up any space.

Pages from the server keep up with the app: when you serve something else, open browser tabs go to it within a couple of seconds, and the list of archives updates as crawls finish or are deleted (while the app is open). The server keeps running after you quit the app. To stop it, press <kbd>enter</kbd> on the server in the list (or on the screen of the crawl it's serving), or run `server stop`.

Anyone who can reach your computer can see what the server serves while it's on. To keep it private, set **Server password** in the settings: browsers then ask for it, with the username `archive`, before showing anything. If the toolkit runs on a server, set **Server address** in the settings to the address people use to reach it, so the app's links use it too.

When the server address starts with `https://` and has a domain name (not `localhost` or an IP address), the server gets a free HTTPS certificate for it from [Let's Encrypt](https://letsencrypt.org) and keeps it renewed, and sends plain `http://` visits to the `https://` address. For that to work, the domain has to point at the computer, and ports 80 and 443 have to be open to the internet. The certificates are kept in a Docker volume, `site-archiving-toolkit-server-data`, so the server doesn't need new ones each time it starts. If something in front of the server already handles HTTPS (a proxy or a load balancer, say), turn off **Automatic HTTPS** in the settings.

To publish an archive, unzip its zip file onto just about any web server.

### Settings

Settings live in the `.env` file next to your crawls. Edit them in the app (press <kbd>s</kbd>) or in any text editor; each one is explained in the file. Delete the file to go back to the defaults. In the app and in the file, they're in two sections.

**Crawling**

| Setting | Default | What it does |
| --- | --- | --- |
| `BROWSERTRIX_ARGS` | `--workers 4 --text` | [Browsertrix Crawler options](https://crawler.docs.browsertrix.com/user-guide/cli-options/) |
| `REDIRECT_TEMPLATE` | `false` | Add `redirect.php` and `.htaccess` files that send missing pages into the archive when it's at the root of an Apache server |
| `SKIP_EXISTING_CRAWLS` | `false` | Skip sites that already have a completed crawl |
| `CRAWLS_DIR` | `crawls` | Where crawls are saved |
| `BROWSERTRIX_IMAGE` | `webrecorder/browsertrix-crawler:latest` | Browsertrix Crawler version to use |

**Web server**

| Setting | Default | What it does |
| --- | --- | --- |
| `SERVER_PORT` | `80` | Port for the web server that serves archives to view in a browser or download as zip files |
| `SERVER_URL` | empty | The address people use to reach the web server, for links. Empty means `http://localhost` (plus the port) |
| `SERVER_HTTPS` | `true` | Get an HTTPS certificate for the server address when it's `https://` with a domain name |
| `SERVER_PASSWORD` | empty | A password for the web server (username `archive`). Empty means no password |
| `ARCHIVE_LIST_TITLE` | `Site archives` | The title of the page that lists every archive. Empty means no title |
| `ARCHIVE_LIST_ZIP_BUTTONS` | `true` | Show a **Download zip** button for each archive on that page |
| `ARCHIVE_LIST_COUNT` | `true` | Show how many archives there are under the page's title |
| `ARCHIVE_LIST_SIZES` | `true` | Show each archive's size on that page, and their total size under its title |
| `ARCHIVE_LIST_DATES` | `true` | Show when each archive was crawled on that page |

Each queued site keeps the settings it was queued with, so changes apply to sites you queue afterwards.

### Upgrading from the script version

Put the new app in the folder you used before. If there's an `archive.ini`, its Browsertrix settings are copied into the new `.env` file the first time the app runs, and your existing crawls show up in the list of finished crawls.

The new version only makes web archives. HTTrack copies made by the script version stay in their crawl folders, but the app can't open them.

## How it works

The app talks to Docker through the `docker` command. Everything else it needs is built into the app: when you first queue a site, it builds a crawler image based on Browsertrix Crawler with the toolkit's queue runner added. A container from that image works through the queue (kept in the `.toolkit` folder) one site at a time. Because the crawling happens in that container, it carries on when the app is closed.

The web server is a second, much smaller image the app builds the first time it's needed: Caddy, plus a small script that zips an archive as it downloads. The app keeps the server's address and what it serves in `.toolkit/server`, writes Caddy's configuration (including the list of archives) there, and reloads the server when it changes. Each page the server sends checks `status.json` at the server's address every 1.5 seconds to keep up with the app.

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
