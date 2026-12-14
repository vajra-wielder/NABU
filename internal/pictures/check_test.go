package pictures

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func testImages(t *testing.T) (jpg, pngData, gifData []byte) {
	img := image.NewRGBA(image.Rect(0, 0, 30, 20))
	for x := 0; x < 30; x++ {
		img.Set(x, x%20, color.RGBA{200, uint8(x * 8), 40, 255})
	}
	var a, b, c bytes.Buffer
	jpeg.Encode(&a, img, nil)
	png.Encode(&b, img)
	gif.Encode(&c, img, nil)
	return a.Bytes(), b.Bytes(), c.Bytes()
}

func TestFault(t *testing.T) {
	jpg, pngData, gifData := testImages(t)
	for name, d := range map[string][]byte{"jpeg": jpg, "png": pngData, "gif": gifData} {
		if Fault(d) != "" {
			t.Errorf("%s: whole picture seen as damaged", name)
		}
		if Fault(d[:len(d)*2/3]) == "" {
			t.Errorf("%s: cut short, seen as whole", name)
		}
		z := append([]byte(nil), d...)
		for i := 0; i < 32; i++ {
			z[i] = 0
		}
		if Fault(z) == "" {
			t.Errorf("%s: zeroed start seen as whole", name)
		}
	}
	// Original files sometimes carry extra bytes after the end: still whole.
	for name, d := range map[string][]byte{"jpeg": jpg, "png": pngData, "gif": gifData} {
		junk := append(append([]byte(nil), d...), bytes.Repeat([]byte("trailer;"), 300)...)
		if f := Fault(junk); f != "" {
			t.Errorf("%s with extra bytes after its end: %s", name, f)
		}
	}
	// A lost write: 4 KB of zeros in the middle of a bigger picture.
	big := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for i := range big.Pix {
		big.Pix[i] = uint8(i * 7 % 251)
	}
	var bb bytes.Buffer
	jpeg.Encode(&bb, big, &jpeg.Options{Quality: 95})
	lost := append([]byte(nil), bb.Bytes()...)
	if len(lost) < 3*4096 {
		t.Fatalf("test picture too small: %d", len(lost))
	}
	for i := 4096; i < 2*4096; i++ {
		lost[i] = 0
	}
	if Fault(bb.Bytes()) != "" || Fault(lost) != "zeros inside (a lost write)" {
		t.Errorf("lost write: %q (the whole one: %q)", Fault(lost), Fault(bb.Bytes()))
	}
	// A PNG stored without compression holds long runs of zeros: its
	// checksums show it is whole; a lost write in it they show too.
	flat := image.NewGray(image.Rect(0, 0, 200, 100))
	var fb bytes.Buffer
	(&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&fb, flat)
	if f := Fault(fb.Bytes()); f != "" {
		t.Errorf("uncompressed PNG: %s", f)
	}
	hole := append([]byte(nil), fb.Bytes()...)
	for i := 0; i < 4096; i++ {
		hole[1000+i] ^= 0x55
	}
	for i := 6000; i < 6000+4096; i++ {
		hole[i] = 0
	}
	if f := Fault(hole); f != "zeros inside (a lost write)" {
		t.Errorf("PNG with a lost write: %q", f)
	}
	if Fault(make([]byte, 5000)) != "zeros, not a picture" {
		t.Error("zeros seen as something else")
	}
	if Fault([]byte("<html>not a picture</html>")) == "" {
		t.Error("a web page seen as a picture")
	}
}

func TestCheckAndForget(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	jpg, pngData, _ := testImages(t)
	s.Put("Good.jpg", jpg)
	s.Put("Good.png", pngData)
	s.Put("Old.jpg", jpg)
	s.Compact() // some in index.bin, some in recent.bin
	s.Put("Cut.jpg", jpg[:len(jpg)/2])
	s.Put("Zeros.png", make([]byte, 500))
	s.Put("Gone.jpg", nil) // known missing: not a picture to check
	res, err := s.Check(CheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pictures != 5 || len(res.Broken) != 2 {
		t.Fatalf("checked %d, broken %d; want 5, 2", res.Pictures, len(res.Broken))
	}
	for _, k := range res.Broken {
		if k != Key("Cut.jpg") && k != Key("Zeros.png") {
			t.Errorf("good picture %x seen as damaged", k)
		}
	}
	if err := s.Forget(res.Broken); err != nil {
		t.Fatal(err)
	}
	if s.Has("Cut.jpg") || s.Has("Zeros.png") || !s.Has("Good.jpg") || !s.Has("Gone.jpg") {
		t.Fatal("forgetting took the wrong pictures")
	}
	if n := s.Stats().Pictures; n != 3 {
		t.Errorf("%d pictures after forgetting, want 3", n)
	}
	// Forgotten stays forgotten when opened again, before and after the
	// index is merged.
	reopen := func() {
		s.log.Close()
		s.log = nil
		for _, f := range s.packs {
			f.Close()
		}
		if s.index != nil {
			s.index.Close()
		}
		if s, err = Open(dir); err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	if s.Has("Cut.jpg") || !s.Has("Old.jpg") || s.Stats().Pictures != 3 {
		t.Fatalf("after reopening: cut %v old %v count %d", s.Has("Cut.jpg"), s.Has("Old.jpg"), s.Stats().Pictures)
	}
	s.Close()
	if s, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	if s.Has("Cut.jpg") || !s.Has("Good.png") || s.Stats().Pictures != 3 {
		t.Fatal("after merging the index")
	}
	// Fetched again, it is kept again.
	s.Put("Cut.jpg", jpg)
	if d, _, _ := s.Get("Cut.jpg"); !bytes.Equal(d, jpg) {
		t.Fatal("fetched again but not kept")
	}
	res, _ = s.Check(CheckOptions{})
	if len(res.Broken) != 0 || res.Pictures != 4 {
		t.Fatalf("second check: %d broken of %d", len(res.Broken), res.Pictures)
	}
	s.Close()
}
