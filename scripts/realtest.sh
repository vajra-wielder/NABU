#!/usr/bin/env bash
# Unattended test of NABU against a real, full-size dump.
#
#   scripts/realtest.sh [folder] [step...]   steps: prepare check serve copy (default: all)
#   scripts\realtest.bat [folder] [step...]  the same, from a Windows terminal
#
# folder is the NABU folder with the dumps (or set NABU_DRIVE). Without one,
# the test folder NABU_TEST names is used, else a folder named like
# "NABU-test" beside the checkout, else the checkout's own test folder.
#
# Environment:
#   NABU_BIN    the nabu program            (default: build ./cmd/nabu)
#   NABU_DRIVE  the NABU folder with dumps  (dump already downloaded)
#   NABU_TEST   the test folder NABU uses when run from the source code
#   WIKI        the wiki to test            (default: enwiki)
#   CRAWL       random articles to open     (default: 3000)
#   PICS        random articles whose pictures are checked (default: 300)
#   PORT        port for the test server    (default: 8765)
#   COPY_TO     where the copy step copies the pictures (default: a folder
#               beside the NABU folder, named like it with "-copy"; kept
#               for the next test, so that one copies only what changed)
#
# Shows each step live, and writes a short report (meant to be read whole)
# with the full logs next to it into the source code, ready to commit:
# docs/realtest/realtest-<wiki>/report.txt. The program it builds to test
# stays in the test folder (<folder>/realtest), out of Git.
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
if [ $# -gt 0 ] && [ -d "$1" ]; then NABU_DRIVE=$1; shift; fi
[ -z "${NABU_DRIVE:-}" ] && [ -n "${NABU_TEST:-}" ] && NABU_DRIVE=$NABU_TEST
if [ -z "${NABU_DRIVE:-}" ]; then # a test folder beside the source code (NABU-test)
	for d in "$(dirname "$ROOT")"/*/; do
		n=$(basename "$d")
		# with dumps: not the copy the copy step makes beside it (NABU-test-copy)
		if [ "${d%/}" != "$ROOT" ] && [ -d "$d/wikipedia" ] && echo "$n" | grep -qiE '^nabu[ _-]*test'; then NABU_DRIVE=${d%/}; break; fi
	done
fi
if [ -z "${NABU_DRIVE:-}" ]; then
	for d in "$ROOT"/*/; do
		n=$(basename "$d")
		if [ -d "$d/wikipedia" ] && echo "$n" | grep -qiE '^nabu[ _-]*test'; then NABU_DRIVE=${d%/}; break; fi
	done
fi
[ -n "${NABU_DRIVE:-}" ] || { echo "No NABU folder: give it as the first argument, or set NABU_DRIVE."; exit 2; }
command -v cygpath >/dev/null && NABU_DRIVE=$(cygpath -u "$NABU_DRIVE") # C:\... from a Windows terminal
DRIVE=$NABU_DRIVE
WIKI=${WIKI:-enwiki}
CRAWL=${CRAWL:-3000}
PICS=${PICS:-300}
PORT=${PORT:-8765}
OUT=$ROOT/docs/realtest/realtest-$WIKI
mkdir -p "$OUT" "$DRIVE/realtest"
REPORT=$OUT/report.txt
STEPS=${*:-prepare check serve copy}

case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) WIN=1 ;; *) WIN= ;; esac
if [ -z "${NABU_BIN:-}" ] && [ -n "$WIN" ] && [ -x "$DRIVE/programs/windows/nabu-windows-amd64.exe" ]; then
	NABU_BIN=$DRIVE/programs/windows/nabu-windows-amd64.exe # test the program on the drive
fi
if [ -z "${NABU_BIN:-}" ]; then
	NABU_BIN=$DRIVE/realtest/nabu${WIN:+.exe}
	GO=go; for g in "$ROOT"/requisites/toolchains/go1.24.7/bin/go "$ROOT"/requisites/toolchains/go1.24.7/bin/go.exe; do [ -x "$g" ] && GO=$g && break; done
	(cd "$ROOT" && CGO_ENABLED=0 GOTOOLCHAIN=local "$GO" build -o "$NABU_BIN" ./cmd/nabu) || { echo "build failed"; exit 1; }
fi

say() { echo "$*" | tee -a "$REPORT"; }
now() { date +%s.%N; }
secs() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%.1f", b-a}'; }

: > "$REPORT"
say "NABU real-data test  $(date -u +%F' '%H:%MZ)  $(uname -s)  $("$NABU_BIN" version 2>&1 | head -1)"
say "drive $DRIVE  wiki $WIKI"
"$NABU_BIN" info --drive "$DRIVE" > "$OUT/info.log" 2>&1
say "$(head -5 "$OUT/info.log")"

run_step() { # name, command...
	local name=$1; shift
	local t0=$(now)
	echo "[$name] running... (live below; also in $OUT/$name.log)"
	"$@" 2>&1 | tee "$OUT/$name.log"
	local rc=${PIPESTATUS[0]}
	echo
	local res=PASS; [ $rc -ne 0 ] && res="FAIL (exit $rc)"
	say "[$name] $res in $(secs "$t0" "$(now)") s"
	[ $rc -ne 0 ] && tr '\r' '\n' < "$OUT/$name.log" | grep -v '^\s*$' | tail -5 | sed 's/^/    /' | tee -a "$REPORT"
	return $rc
}

for step in $STEPS; do case $step in
prepare)
	run_step prepare "$NABU_BIN" prepare --full-text --drive "$DRIVE"
	say "    title index $(du -sh "$DRIVE/indexes" 2>/dev/null | cut -f1), full-text $(du -sh "$DRIVE/search" 2>/dev/null | cut -f1), dumps $(du -sh "$DRIVE/wikipedia" | cut -f1)"
	;;
check)
	run_step check "$NABU_BIN" check --drive "$DRIVE" "$WIKI"
	tr '\r' '\n' < "$OUT/check.log" | grep -v '^\s*$' | grep -v '^ *checking ' | grep -E 'bundles|pictures/' | sed 's/^ */    /' | tee -a "$REPORT"
	;;
serve)
	# NABU_FROM_COPY: serve from this very program, not a copy it starts
	# apart (one that would outlive the test and keep the port).
	NABU_FROM_COPY=1 "$NABU_BIN" --drive "$DRIVE" --offline --no-browser --port "$PORT" > "$OUT/server.log" 2>&1 &
	SRV=$!
	trap 'kill $SRV 2>/dev/null' EXIT
	t0=$(now)
	for _ in $(seq 600); do curl -s -o /dev/null "http://127.0.0.1:$PORT/nabu/api/ping" && break; sleep 0.5; done
	say "[startup] server answering after $(secs "$t0" "$(now)") s"
	BASE=http://127.0.0.1:$PORT/$WIKI

	# get URL -> "code seconds bytes"; follows NABU's redirects (a title
	# like "UK" leads to its article, the way a reader's click does)
	get() { curl -s -L -o "$OUT/last.html" -w '%{http_code} %{time_total} %{size_download}' --max-time 60 "$1"; }
	# percent-encode UTF-8 bytes (no python3 needed: Windows has none by default)
	enc() { local LC_ALL=C s=$1 i c o=; for ((i=0; i<${#s}; i++)); do c=${s:i:1}
		case $c in [A-Za-z0-9._~/-]) o+=$c ;; *) printf -v c '%%%02X' "'$c"; o+=${c: -3} ;; esac; done; echo "$o"; }
	# stats over a file of seconds -> "median max"
	stats() { sort -n "$1" | awk '{a[NR]=$1} END{if(NR==0){print "- -";exit} printf "%.3f %.3f", a[int((NR+1)/2)], a[NR]}'; }

	timed_set() { # label, kind(wiki|search|full), items...
		local label=$1 kind=$2; shift 2
		: > "$OUT/t_$label"; local fails=0 n=0 url
		for it in "$@"; do
			n=$((n+1))
			case $kind in
			wiki) url="$BASE/wiki/$(enc "${it// /_}")" ;;
			search) url="$BASE/search?list=1&q=$(enc "$it")" ;;
			full) url="$BASE/search?q=$(enc "$it")" ;;
			esac
			read -r code t size <<< "$(get "$url")"
			echo "$t" >> "$OUT/t_$label"
			if [ "$code" = 404 ]; then
				echo "$label $it" >> "$OUT/missing.log" # not in this wiki: fine
			elif [ "$code" != 200 ] || [ "${size:-0}" -lt 500 ]; then
				fails=$((fails+1)); echo "$label FAIL $code $size $it" >> "$OUT/failures.log"
			fi
		done
		read -r med max <<< "$(stats "$OUT/t_$label")"
		say "[$label] $n requests, $fails failed, median ${med}s, max ${max}s"
	}
	: > "$OUT/failures.log"; : > "$OUT/missing.log"

	timed_set titles search "Paris" "albert einstein" "The Beatles" "quantum mech" "Mount Everest" \
		"New York City" "zebra" "Dostoevsky" "Москва" "café" "C++" "AC/DC" "World War II" \
		"photosynthesis" "Tokyo" "Python (programming language)" "Ω" "1984" "Ludwig van" "q"
	timed_set fulltext full "theory of relativity" "largest desert" "invented the telephone" \
		"capital of Mongolia" "boiling point of water" "first moon landing" "chlorophyll" \
		"migration of birds" "Silk Road trade" "volcanic eruption"
	timed_set long wiki "United States" "World War II" "List of common misconceptions" "Donald Trump" \
		"India" "COVID-19 pandemic" "Barack Obama" "Elizabeth II" "Russian invasion of Ukraine" "Albert Einstein"
	timed_set odd wiki "C++" "AC/DC" "Ω" "%" "Æon Flux" "São Paulo" "Tōkyō" "UK" "USA" "Main Page" \
		"Lord of the Rings" "Schrödinger's cat" "Sign (mathematics)" "Brazil national football team"

	# random crawl: follow /random, record failures, timings and slow pages.
	# One curl fetches them all over one connection, and bash reads its
	# lines: starting programs for each article (curl, grep, awk) took
	# longer on Windows than NABU took to answer. A page that makes NABU
	# fail comes back without code 200, and the server log is read below.
	: > "$OUT/t_crawl"; : > "$OUT/slow.log"; cf=0; i=0
	for ((n = 1; n <= CRAWL; n++)); do printf 'url = "%s/random?n=%d"\noutput = "last.html"\n' "$BASE" "$n"; done > "$OUT/crawl.curl"
	while read -r code t size url; do
		i=$((i+1))
		echo "$t" >> "$OUT/t_crawl"
		if [ "$code" != 200 ] || [ "${size:-0}" -lt 500 ]; then
			cf=$((cf+1)); echo "crawl FAIL $code $size $url" >> "$OUT/failures.log"
		fi
		[ "${t%%.*}" -ge 2 ] 2>/dev/null && echo "slow $t $url" >> "$OUT/slow.log"
		[ $((i % 50)) -eq 0 ] || [ "$i" = "$CRAWL" ] && printf '\r  crawl: %d / %d articles, %d failed ' "$i" "$CRAWL" "$cf"
	done < <(cd "$OUT" && curl -s -L --max-time 60 -K crawl.curl -w '%{http_code} %{time_total} %{size_download} %{url_effective}\n')
	rm -f "$OUT/crawl.curl"
	echo
	read -r med max <<< "$(stats "$OUT/t_crawl")"
	say "[crawl] $CRAWL random articles, $cf failed, median ${med}s, max ${max}s, $(wc -l < "$OUT/slow.log" 2>/dev/null || echo 0) over 2 s"

	nf=$(wc -l < "$OUT/failures.log")
	say "[failures] $nf total$([ "$nf" -gt 0 ] && echo ", first ones:")"
	head -10 "$OUT/failures.log" | sed 's/^/    /' | tee -a "$REPORT"
	[ -s "$OUT/missing.log" ] && say "[missing] not in this wiki (not a failure): $(cut -d' ' -f2- "$OUT/missing.log" | paste -sd, -)"
	errs=$(grep -ci 'panic\|error' "$OUT/server.log")
	say "[server log] $errs error/panic lines$([ "$errs" -gt 0 ] && echo ", first ones:")"
	grep -i 'panic\|error' "$OUT/server.log" | head -5 | cut -c1-200 | sed 's/^/    /' | tee -a "$REPORT"
	if [ -r "/proc/$SRV/winpid" ]; then # Git Bash: ask Windows for the peak working set
		peak=$(powershell.exe -NoProfile -Command "[math]::Round((Get-Process -Id $(cat /proc/$SRV/winpid)).PeakWorkingSet64/1MB)" 2>/dev/null | tr -d '\r')
	else
		peak=$(awk '/VmHWM/{print int($2/1024)}' "/proc/$SRV/status" 2>/dev/null)
	fi
	say "[memory] server peak RSS ${peak:-n/a}${peak:+ MB}"

	# Pictures kept for reading offline: what NABU says of them, and the
	# whole-wiki download's own record (pictures/<wiki>/job.json).
	st=$(curl -s --max-time 20 "http://127.0.0.1:$PORT/nabu/api/status")
	line=$(printf '%s' "$st" | tr '{' '\n' | grep "\"wiki\":\"$WIKI\"" | grep -o '"line":"[^"]*"' | head -1 | sed 's/^"line":"//; s/"$//')
	say "[pictures] ${line:-none kept}"
	pic_cover() { # label, then a curl config of articles to open: what readers see offline
		local label=$1 dir="$OUT/pics"
		rm -rf "$dir"; mkdir -p "$dir"
		(cd "$dir" && curl -s -L --max-time 60 -K "$2"; true)
		# every picture an article asks for, the first being its main one
		(cd "$dir" && grep -o 'src="/nabu/img/[^"]*"' a*.html 2>/dev/null) |
			sed 's/^\(a[0-9]*\)\.html:src="\(.*\)"$/\1 \2/; s/&amp;/\&/g; s/&#39;/'"'"'/g' > "$dir/refs"
		awk '{print $2}' "$dir/refs" | sort -u | awk -v b="http://127.0.0.1:$PORT" '{printf "url = \"%s%s\"\noutput = \"pic.bin\"\n", b, $1}' > "$dir/pics.curl"
		: > "$dir/got"
		[ -s "$dir/pics.curl" ] && (cd "$dir" && curl -s --max-time 60 -K pics.curl -w '%{http_code} %{time_total} %{size_download} %{url_effective}\n') >> "$dir/got"
		local arts; arts=$(ls "$dir"/a*.html 2>/dev/null | wc -l)
		awk '$1 == 200 {print $2}' "$dir/got" > "$dir/times"
		read -r med max <<< "$(stats "$dir/times")"
		say "[$label] $(awk -v med="$med" -v max="$max" -v arts="$arts" -v b="http://127.0.0.1:$PORT" '
			FNR == NR { u = $4; sub("^" b, "", u); ok[u] = ($1 == 200); if ($1 == 200) { n++; kb += $3/1024 }; next }
			{ refs++; if (ok[$2]) shown++; if (!($1 in seen)) { seen[$1] = 1; withpic++; if (ok[$2]) main++ } }
			END {
				printf "%d articles, %d with pictures: main picture shows in %d (%.0f%%); all pictures: %d of %d shown (%.0f%%)", arts, withpic, main, (withpic ? 100*main/withpic : 0), shown, refs, (refs ? 100*shown/refs : 0)
				if (n) printf "; from the drive: median %ss, max %ss, %.0f KB each", med, max, kb/n
			}' "$dir/got" "$dir/refs")"
		rm -rf "$dir"
	}
	for ((n = 1; n <= PICS; n++)); do printf 'url = "%s/random?n=p%d"\noutput = "a%d.html"\n' "$BASE" "$n" "$n"; done > "$OUT/pics-random.curl"
	pic_cover "pictures offline" "$OUT/pics-random.curl"
	n=0; for t in "United States" "World War II" "India" "Barack Obama" "Elizabeth II" "Albert Einstein" \
		"Paris" "Tokyo" "Mount Everest" "Photosynthesis" "The Beatles" "Moon" "Ancient Egypt" "Leonardo da Vinci"; do
		n=$((n+1)); printf 'url = "%s/wiki/%s"\noutput = "a%d.html"\n' "$BASE" "$(enc "${t// /_}")" "$n"
	done > "$OUT/pics-long.curl"
	pic_cover "pictures long articles" "$OUT/pics-long.curl"
	rm -f "$OUT/pics-random.curl" "$OUT/pics-long.curl"
	job="$DRIVE/pictures/$WIKI/job.json"
	if [ -f "$job" ]; then
		num() { grep -o "\"$1\": *[0-9.]*" "$job" | head -1 | sed 's/.*: *//'; }
		boolv() { grep -o "\"$1\": *[a-z]*" "$job" | head -1 | sed 's/.*: *//'; }
		mode=$(grep -o '"mode": *"[^"]*"' "$job" | sed 's/.*: *"//; s/"$//; s/^lead$/main/; s/^all$/every/')
		fetched=$(num fetched); missing=$(num missing); secs=$(num seconds)
		pass=$(num pass); stream=$(num stream); streams=$(num streams)
		rate=$(awk -v f="${fetched:-0}" -v s="${secs:-0}" 'BEGIN{ if (s > 0) printf "%d", f*3600/s; else print "-" }')
		hours=$(awk -v s="${secs:-0}" 'BEGIN{ printf "%.1f", s/3600 }')
		say "[pictures job] $mode pictures: ${fetched:-0} downloaded, ${missing:-0} not on Wikimedia, in ${hours} h of running (${rate} an hour); pass $(( ${pass:-0} + 1 )) of 3 (long articles first), bundle ${stream:-0} of ${streams:-?}; Essentials first: $( [ "$(boolv first_done)" = true ] && echo done || echo not yet ); finished: $(boolv done)"
		# Where the time went (recorded since the version that keeps "time").
		if grep -q '"download_ms"' "$job"; then
			say "[pictures time] $(awk -v s="${secs:-0}" -v dl="$(num downloads)" -v by="$(num bytes)" \
				-v dms="$(num download_ms)" -v rms="$(num rate_ms)" -v lk="$(num lookups)" -v lms="$(num lookup_ms)" \
				-v sd="$(num slow_downs)" -v pms="$(num paused_ms)" -v oms="$(num offline_ms)" -v run="$(num run_ms)" '
				function h(m) { return sprintf("%.1f h", m/3600000) }
				BEGIN {
					if (run > 0) printf "of %.1f h measured (%d pictures, %d an hour): ", run/3600000, dl, dl*3600000/run
					else printf "of %.1f h: ", s/3600
					printf "downloading %s (2 at a time, added up; %.2f s a picture, %.0f KB each), ", h(dms), (dl > 0 ? dms/dl/1000 : 0), (dl > 0 ? by/dl/1024 : 0)
					printf "speed limit %s, lookups %s (%d requests), ", h(rms), h(lms), lk
					printf "slowed down by Wikimedia %s (%d times), waiting for the connection %s", h(pms), sd, h(oms)
					rest = run - dms/2 - rms/2 - lms - pms - oms # downloads and their waits run 2 at a time
					if (run > 0 && rest > 0) printf ", the rest (reading articles, choosing and keeping pictures) %s", h(rest)
				}')"
		else
			say "[pictures time] not recorded yet (the download has not run since this was added)"
		fi
	else
		say "[pictures job] none started (the home page's Keep main pictures, or: nabu pictures $WIKI)"
	fi
	kill $SRV 2>/dev/null
	;;
copy)
	# Make a copy, of the pictures (the dump is copied the same way, and is
	# big). The copy stays: the first copy here takes what was downloaded
	# since the last test; the second, straight after, finds nothing new.
	COPY_TO=${COPY_TO:-$(dirname "$DRIVE")/$(basename "$DRIVE")-copy}
	if [ ! -d "$DRIVE/pictures/$WIKI" ] && [ ! -d "$DRIVE/pictures/commons" ]; then
		say "[copy] skipped: no pictures kept"
	else
		for name in copy copy-again; do
			run_step "$name" "$NABU_BIN" copy --drive "$DRIVE" --to "$COPY_TO" --wikis "$WIKI" --without articles,search,indexes,collections
			say "    $(tr '\r' '\n' < "$OUT/$name.log" | grep -E '^(Done|Stopped|Copying)' | tail -1)"
		done
		say "    the copy is kept in $COPY_TO for the next test"
	fi
	;;
*) echo "unknown step $step"; exit 2 ;;
esac; done
say "done. Full logs in $OUT"
