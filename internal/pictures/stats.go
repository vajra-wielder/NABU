package pictures

import (
	"sync/atomic"
	"time"
)

// Where a picture download's time goes, so it can be told what holds it
// back: Wikimedia answering slowly, asking NABU to slow down, or the
// connection gone. Kept in the job (pictures/<wiki>/job.json), added up
// over every run, and shown by the real-data test.
type FetchStats struct {
	Downloads  int64 `json:"downloads"`   // pictures downloaded (or tried)
	Bytes      int64 `json:"bytes"`       // as downloaded, before shrinking
	DownloadMS int64 `json:"download_ms"` // time in downloads, both at a time added
	RateMS     int64 `json:"rate_ms"`     // waited to stay under 16 Mbps
	Lookups    int64 `json:"lookups"`     // API requests (50 pictures each)
	LookupMS   int64 `json:"lookup_ms"`   // time in them, and between them (0.4 s apart)
	SlowDowns  int64 `json:"slow_downs"`  // times Wikimedia said 429 or 503
	PausedMS   int64 `json:"paused_ms"`   // waited because it did
	OfflineMS  int64 `json:"offline_ms"`  // waited for the connection to come back
	RunMS      int64 `json:"run_ms"`      // the job's running time these cover
}

func (a FetchStats) add(b FetchStats, sign int64) FetchStats {
	return FetchStats{
		Downloads: a.Downloads + sign*b.Downloads, Bytes: a.Bytes + sign*b.Bytes,
		DownloadMS: a.DownloadMS + sign*b.DownloadMS, RateMS: a.RateMS + sign*b.RateMS,
		Lookups: a.Lookups + sign*b.Lookups, LookupMS: a.LookupMS + sign*b.LookupMS,
		SlowDowns: a.SlowDowns + sign*b.SlowDowns, PausedMS: a.PausedMS + sign*b.PausedMS,
		OfflineMS: a.OfflineMS + sign*b.OfflineMS, RunMS: a.RunMS + sign*b.RunMS,
	}
}

// fetchCounters are a Fetcher's running totals. atomic.Int64, not int64
// with sync/atomic: aligned on 32-bit processors too (a Raspberry Pi).
type fetchCounters struct {
	downloads, bytes, downloadMS, rateMS, lookups, lookupMS, slowDowns, pausedMS, offlineMS atomic.Int64
}

// Stats returns the fetcher's totals since it was made (none for a nil one).
func (f *Fetcher) Stats() FetchStats {
	if f == nil {
		return FetchStats{}
	}
	c := &f.counts
	return FetchStats{
		Downloads: c.downloads.Load(), Bytes: c.bytes.Load(), DownloadMS: c.downloadMS.Load(), RateMS: c.rateMS.Load(),
		Lookups: c.lookups.Load(), LookupMS: c.lookupMS.Load(), SlowDowns: c.slowDowns.Load(), PausedMS: c.pausedMS.Load(),
		OfflineMS: c.offlineMS.Load(),
	}
}

// WaitedOffline records time waited for the connection to come back.
func (f *Fetcher) WaitedOffline(d time.Duration) {
	if f != nil {
		f.counts.offlineMS.Add(d.Milliseconds())
	}
}

func ms(d time.Duration) int64 { return d.Milliseconds() }
