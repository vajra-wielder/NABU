<p align="center"><img src="internal/web/assets/nabu.svg" width="96" alt=""></p>

<h1 align="center">NABU</h1>
<p align="center"><em>Wikipedia on a pen drive. No internet, no installation.</em></p>

---

Nabu was the Babylonian god of scribes and wisdom; his temples kept the tablets so
knowledge outlived the people who wrote it. This NABU keeps Wikipedia.

Put NABU and a Wikipedia on a USB stick, plug it into almost any computer, double-click
**Start NABU**, and Wikipedia opens in the browser, with its infoboxes, footnotes,
tables and links, entirely offline. NABU reads Wikimedia's own monthly dump files as
they are, so English Wikipedia takes about 22 GB instead of the ~110 GB of other
offline copies, and an article opens in a few hundredths of a second, even from a stick.

## Contents

- [Quick start](#quick-start)
- [What it does](#what-it-does)
- [Languages and other wikis](#languages-and-other-wikis)
- [How much room it takes](#how-much-room-it-takes)
- [Keeping it up to date](#keeping-it-up-to-date)
- [Looking after the drive](#looking-after-the-drive)
- [Giving NABU to someone](#giving-nabu-to-someone)
- [Computers it runs on](#computers-it-runs-on)
- [Command line](#command-line)
- [Building NABU](#building-nabu)
- [Limits](#limits)
- [Credits and licences](#credits-and-licences)

## Quick start

| Computer | Double-click |
|---|---|
| Windows | `Start NABU (Windows).bat` |
| Mac | `Start NABU (Mac).command`; the first time, right-click it and choose **Open** |
| Linux | `start-nabu-linux.sh` (or run `sh start-nabu-linux.sh`) |

**Empty drive?** While online, double-click **Set up NABU** for your computer (or run
`sh set-up-nabu-linux.sh`). It does everything in one go, with a timer for each step:
it downloads the newest English Wikipedia, prepares it, builds search inside
articles, saves the Essentials and starts gathering pictures. If it stops halfway, run
it again to carry on. Run it next month to update.

Or open NABU and pick a language on the **Get & update** page.

Close the small NABU window, or click **Turn off NABU**, when you are done. The drive
can be pulled out at any time, even while NABU is running (see
[Looking after the drive](#looking-after-the-drive)).

## What it does

**Reading**
- Search by title from the box on every page (press <kbd>/</kbd>). Capitals and accents
  don't matter.
- **Search inside articles** finds every article that mentions a word or phrase, with
  highlighted snippets. It is optional: it is built once per dump, and the search page
  offers to build it.
- **What links here** on every article, and category pages that list their
  articles (these need search inside articles).
- **Related articles**: the navigation boxes at the end of articles (the planets,
  the vitamins, a band's albums), closed until opened. They come with dumps downloaded
  from December 2026 on (about 0.4% more room); a drive set up before shows them after
  its next update.
- A contents sidebar, link previews on hover, Day and Night themes, and adjustable
  text size and width (the **Aa** button).
- **Places**: articles with coordinates show an offline world map and the nearest
  articles.
- **Pictures**: dumps hold text only, so NABU fetches pictures when the computer is
  online and keeps each one it shows on the drive. To have them before going offline,
  each Wikipedia's card on the home page offers **Keep main pictures** or **Keep all
  pictures**. For English, the Essentials and the articles they link to get their
  pictures first, within the first hour or two.

**Keeping things**
- **Save** an article to read later, and see your reading history. Both are kept on the
  drive and travel with it. History can be turned off.
- **Collections**: named groups of articles. Each article is saved as its own copy, with
  its pictures, in `collections/<name>/`, and opens in any browser without NABU. A
  collection can be read and printed as one book (`book.html`).
- **Essentials**: one button on *Saved & recent* makes ten collections of 268 English
  Wikipedia articles worth having when there is no help to call: first aid, medicine,
  water, food, farming, shelter and fire, tools, navigation and radio, energy and
  natural dangers. **Print all the Essentials** gives them as one printable book. The
  list is in `internal/essentials/essentials.txt`.

**Sharing**
- **Share on Wi-Fi** (bottom of every page) lets phones and other computers on the same
  network read NABU by scanning a QR code. No internet is needed; a phone's hotspot is
  enough. Other devices can read and search, but only the computer running NABU can
  change the drive.
- **Make a copy** puts NABU on another stick (see
  [Giving NABU to someone](#giving-nabu-to-someone)).

## Languages and other wikis

**Get & update** offers the ten languages that together cover the most land: 91% of
the inhabited world, by counting each country's official languages.
`docs/language_coverage.py` shows how they were chosen.

| Language | Dump size | Main areas |
|---|---:|---|
| English | 25.4 GB | Canada, USA, Australia, India, Nigeria, South Africa and 50+ more |
| Russian | 5.9 GB | Russia, Kazakhstan, Belarus, Central Asia |
| Arabic | 2.1 GB | North Africa and the Arab world |
| Spanish | 5.1 GB | Latin America, Spain |
| Portuguese | 2.7 GB | Brazil, Angola, Mozambique, Portugal |
| Chinese | 3.4 GB | China, Taiwan |
| French | 6.9 GB | Francophone Africa, France |
| Persian | 1.5 GB | Iran, Afghanistan |
| Danish | 0.5 GB | Greenland, Denmark |
| Indonesian | 1.3 GB | Indonesia |

All ten fit on a 64 GB stick without pictures. Sizes are for November 2026's dumps.

It also offers a dictionary, a travel guide and textbooks, which read and search like
a Wikipedia:

| Wiki | Size | What it is |
|---|---:|---|
| English Wiktionary | 2 GB | Meanings, pronunciation, origins and translations of words from every language |
| Simple English Wiktionary | 8 MB | A small dictionary in simple English |
| English Wikivoyage | 137 MB | Travel guide: getting around, staying safe, where to sleep and eat |
| English Wikibooks | 209 MB | Textbooks and manuals, including the Cookbook |

Any other Wikimedia dump works too, e.g. `nabu download frwiktionary`, or copy its two
files into `wikipedia/`. Other languages' Wiktionaries show their entries more plainly
than the English ones.

## How much room it takes

NABU is planned around a **125 GB drive** holding English, or English and one more
language. When NABU puts a dump on the drive, it leaves out the pages a reader never
sees (discussions, templates, drafts), so English takes about 22 GB.

| Part | English only | English and French |
|---|---:|---:|
| Programs for Windows, Mac and Linux | 0.1 GB | 0.1 GB |
| English: text, title index, search inside articles | 25.7 GB | 25.7 GB |
| French: text and title index | | 6.6 GB |
| **Without pictures** | **25.8 GB** | **32.4 GB** |
| English's main pictures (3.3 million) | 53.9 GB | 53.9 GB |
| **With main pictures** | **79.7 GB** | **86.3 GB** |
| **With pictures up to the 85 GB limit** | **111 GB** | **117 GB** |

- Pictures are kept 250 px wide, about 17 KB each. They are stored once for all
  languages, and other languages show English's pictures, so a second language
  needs little extra room.
- The picture limit is set on the Updates page. When it is reached, the longest
  articles are the ones that have their pictures.
- `nabu plan` prints this for any drive size and second language.
- Fetching pictures follows Wikimedia's rules for programs: 2 at a time, about 9,000
  an hour. A small language takes about a day, and English's main pictures about two
  weeks of the computer being on. Essentials and the longest articles get theirs
  first. Any computer can carry on where another stopped.

Every part of NABU is its own folder, and each has an `ABOUT THIS FOLDER.txt`. Only a
Wikipedia and the programs are needed; leave out anything else to make a smaller copy.

```
NABU/
├── Start NABU (Windows).bat, Start NABU (Mac).command, start-nabu-linux.sh
├── programs/        NABU for Windows, Mac and Linux               (needed)
├── wikipedia/       the dumps, two files per wiki                  (needed)
├── indexes/         title indexes, 2–3% of the dumps (rebuilt if missing)
├── search/          search inside articles, about 12% of the dumps
├── repair/          repair data, about 3% of the dumps
├── pictures/        pictures kept for offline reading
├── collections/     your collections, each readable without NABU
└── personal/        saved articles, history, settings (leave out when giving NABU away)
```

Format the drive as **exFAT** (every computer reads and writes it). FAT32 works too.
Avoid NTFS: Macs can't write to it.

## Keeping it up to date

Wikimedia publishes a new dump of every wiki each month. When the computer is online,
NABU checks for one and shows **Update available** with its date and size. Turn on
*download updates automatically* on the **Get & update** page to fetch updates by
themselves.

- Downloads resume after a dropped connection or a restart, and every file is
  checked against Wikimedia's checksum.
- The new dump downloads to the computer's disk and only the finished one goes to the
  drive, so no spare room is needed on the drive.
- The old dump stays readable until the new one is ready. Indexes are rebuilt for it,
  and saved articles, history and collections are kept.

**Small updates.** A new dump is the only way to update everything (English: about
23 GB). If you are only online briefly:
- **Update them from the web** (on *Saved & recent*) fetches just the Essentials as
  they are now, a few megabytes.
- **Update from the web** does the same for any collection.

## Looking after the drive

**Pulling it out.** Once a page has loaded, the drive can be pulled out at any moment
without ejecting it. NABU runs from a copy of itself on the computer and keeps nothing
open on the drive. Pages say the drive is gone and carry on when it is plugged back in,
into any port. The bottom of every page says whether it is safe, or what NABU is
writing; anything interrupted carries on later.

**Checking it.** **Check the drive** (bottom of every page, or `nabu check`) reads
everything and names any damaged articles.
- With **repair data** (`nabu protect`, about 3% of the drive), damage is mended on
  the spot. Setup makes repair data by itself.
- Without repair data, damaged parts can be copied back from another NABU drive with
  the same dump.
- Pictures are read too. Damaged ones can be downloaded again with one click.

**Battery.** On battery, picture downloads and index building pause until the
computer is plugged in, so the battery lasts for reading. A setting on the Updates page
turns this off.

## Giving NABU to someone

**Make a copy** (bottom of every page) copies NABU onto another stick. Tick the
languages, the kinds of computer and the extras; the page shows the size as you go.
Your `personal/` folder stays behind unless you tick it. Copying onto a stick that
already has NABU copies only what changed, so the same button updates a friend's drive.
Pictures downloaded since the last copy are added to the end of the copied picture
files rather than copied whole again.

```bash
nabu copy --to /media/STICK/NABU --wikis en,fr --systems windows --without search
```

Copying folders by hand in a file manager works too.

## Computers it runs on

| | Oldest supported |
|---|---|
| Windows | Windows 10 (Windows 7 SP1 and 8 with the legacy program), Intel, AMD and ARM |
| Mac | macOS 11 (10.13–10.15 with the legacy program), Intel and Apple silicon |
| Linux | any 64- or 32-bit PC, Chromebooks with Linux, every Raspberry Pi |

That is about 97% of desktop and laptop computers. NABU needs about 1 GB of memory and
nothing installed; the launchers pick the right program. On first start, Windows may
warn about an unknown program (*More info → Run anyway*).

On a 1 GB Raspberry Pi, build search inside articles for English on another computer.
It travels with the drive, and the Pi reads it fine.

[docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) has the details.

## Command line

```text
nabu [flags]                 start NABU and open the browser
  --drive DIR                the NABU folder (the launchers pass it)
  --lan                      share with phones and computers on the same network
  --offline                  never use the network
  --no-browser               don't open a browser
  --window                   open in an app window (Chrome, Edge)
  --port 8080                port to try first
nabu setup [--wikis en]      everything in one go, once online
nabu download <wiki>         download a dump: en, fr, enwiki, enwiktionary... (Ctrl+C pauses)
nabu prepare [--full-text]   build title indexes now, and search inside articles
             [--rebuild]     build them again with this version of NABU
nabu pictures <wiki> [--all] keep a wiki's main pictures (or all) on the drive
nabu check [<wiki>...]       find and repair damage
nabu protect [<wiki>...]     make repair data
nabu copy --to DIR ...       copy NABU for someone else
nabu plan [<wiki>] [--size GB]
                             how a drive of that size is best filled
nabu export <wiki> [--text]  every article's links, categories, infoboxes... as JSON
nabu info                    the dumps on the drive and their state
nabu version
```

## Building NABU

NABU is written in Go, using only Go's standard library. You need a Unix-like shell
(Linux, macOS, or Git Bash on Windows) and `curl`.

```bash
scripts/fetch-requisites.sh
```

```bash
scripts/build.sh
```

The first fetches the two pinned Go toolchains (1.24.7, and 1.20.14 for Windows 7 and
older Macs) and checks them. The second builds every program into `dist/NABU/`; copy
its contents to the stick. `WITH_SOURCE=1 scripts/build.sh` also puts the source on
the drive, so NABU can be rebuilt there with no internet. Pinned versions are listed
in [`requisites/requisites.lock`](requisites/requisites.lock).

Every push is tested on Windows, Linux and Raspberry Pi (ARM, in an emulator), and
built for every system. Pushing a tag such as `v1.0.0` publishes a release with the
drive as a zip.

**Developing.** Nobody using NABU needs Go: the drive carries ready-made programs. To run
NABU from the source code, no Go needs installing either: `scripts\nabu.bat` (Windows,
with Git for Windows) or `scripts/nabu.sh` builds and runs it with the Go pinned in
`requisites/`, fetching that once if it is missing:

```bat
scripts\nabu.bat protect
```

```bat
scripts\nabu.bat prepare --full-text --rebuild
```

With Go of your own: `go test ./...`, and `go run ./cmd/nabu --library testdata --offline`.

Run from the source, NABU keeps its data in a test folder rather than a drive: a folder
named like `NABU-test` beside the checkout, or `Nabu Test system/` inside it (ignored by
Git). Put real dumps there to try them. `scripts/test-all.sh` (`scripts\test-all.bat`
on Windows) runs every test on that real data and writes the results to
`docs/realtest/`.

## Limits

- **Templates are approximated.** Wikipedia's templates run on Wikimedia's servers, so
  NABU has its own versions of the ones readers need: infoboxes, citations, dates,
  units, coordinates and more. Rare ones are shown plainly or left out.
- **Formulas** are turned into MathML, which browsers display: 99.7% of the formulas
  of English Wikipedia's articles (sampled), chemistry (H₂O, reactions) included. The
  rest show their TeX source. Very old browsers (Internet Explorer) show them plainly.
- **What links here** counts links written in articles. It leaves out links made by
  templates and links through another name of the article (a redirect). Category pages
  list articles, not subcategories.
- **Pictures** are 250 px wide, not full size, and take time to gather. Most are under
  free licences, but English Wikipedia also shows some non-free images (logos, album
  covers); think twice before handing out many copies of a drive with pictures.
- **Collection copies are snapshots.** They don't change when the dump is updated;
  **Refresh copies** or **Update from the web** brings them up to date.
- **Search inside articles for English** takes 30–60 minutes to build on a laptop and
  adds about 12% of the dump. Before it starts, NABU times a sample and says how long
  it will take.

## Credits and licences

- NABU: MIT, see [LICENSE](LICENSE).
- Wikipedia and its sister wikis: [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/),
  by their volunteer authors. Dumps published by the Wikimedia Foundation.
- Libertinus Serif: SIL Open Font License 1.1.
- World map: Natural Earth (public domain) via world-atlas 2.0.2 (ISC).
