package qr

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		n, ver int
	}{{1, 1}, {14, 1}, {15, 2}, {84, 5}, {85, 6}, {152, 8}, {153, 9}, {213, 10}} {
		code, err := Encode(strings.Repeat("a", c.n))
		if err != nil {
			t.Fatalf("%d bytes: %v", c.n, err)
		}
		if code.Version != c.ver || code.Size != c.ver*4+17 {
			t.Errorf("%d bytes: version %d size %d, want version %d", c.n, code.Version, code.Size, c.ver)
		}
	}
	if _, err := Encode(strings.Repeat("a", 214)); err != ErrTooLong {
		t.Errorf("214 bytes: %v, want ErrTooLong", err)
	}
}

// The finders and timing lines are where a reader looks first.
func TestFunctionPatterns(t *testing.T) {
	c, _ := Encode("https://example.ts.net/m/#pair=abc")
	for _, p := range [][2]int{{0, 0}, {c.Size - 7, 0}, {0, c.Size - 7}} {
		for i := 0; i < 7; i++ {
			if !c.Dark(p[0]+i, p[1]) || !c.Dark(p[0], p[1]+i) {
				t.Fatalf("finder at %v has a light edge", p)
			}
		}
		if c.Dark(p[0]+1, p[1]+1) || !c.Dark(p[0]+3, p[1]+3) {
			t.Fatalf("finder at %v is not ringed", p)
		}
	}
	for i := 8; i < c.Size-8; i++ {
		if c.Dark(i, 6) != (i%2 == 0) || c.Dark(6, i) != (i%2 == 0) {
			t.Fatalf("timing pattern broken at %d", i)
		}
	}
	if !c.Dark(8, c.Size-8) {
		t.Fatal("no dark module")
	}
}

// What reads it in practice: a camera through a decoder that knows nothing
// of this one. Needs node and the jsqr and pngjs packages in the folder
// ORGS_JSQR names (npm install jsqr pngjs there); skipped otherwise.
func TestDecodesWithJsQR(t *testing.T) {
	dir := os.Getenv("ORGS_JSQR")
	if dir == "" {
		t.Skip("ORGS_JSQR not set")
	}
	texts := []string{
		"hi",
		"https://box.tail1234.ts.net/m/#pair=Q2xhdWRlUGFpcg&u=ian",
		strings.Repeat("orgs mobile pairing ", 7),
		strings.Repeat("x", 200),
	}
	for _, text := range texts {
		c, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}
		const scale, quiet = 6, 4
		n := (c.Size + 2*quiet) * scale
		img := image.NewGray(image.Rect(0, 0, n, n))
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				v := uint8(255)
				if c.Dark(x/scale-quiet, y/scale-quiet) {
					v = 0
				}
				img.SetGray(x, y, color.Gray{v})
			}
		}
		file := filepath.Join(t.TempDir(), "qr.png")
		f, _ := os.Create(file)
		png.Encode(f, img)
		f.Close()
		script := `const fs=require('fs'),{PNG}=require('pngjs'),jsQR=require('jsqr');
const p=PNG.sync.read(fs.readFileSync(process.argv[1]));
const r=jsQR(new Uint8ClampedArray(p.data),p.width,p.height);
process.stdout.write(r?r.data:'<<none>>');`
		cmd := exec.Command("node", "-e", script, file)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("node: %v", err)
		}
		if string(out) != text {
			t.Errorf("version %d mask %d read as %q, want %q", c.Version, c.Mask, out, text)
		}
	}
}
