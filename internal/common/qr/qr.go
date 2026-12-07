// Package qr draws a QR code: byte mode, error correction level M, versions 1
// to 10 (up to 213 bytes). Enough for a url with a pairing code in it, which
// is what `orgs pair` puts on the screen for a phone to read.
//
// Written here rather than pulled in because the whole of it is a page of
// arithmetic, and the alternative was a dependency for one command. It follows
// the layout of Project Nayuki's reference encoder; jsQR reads what it draws
// (TestDecodesWithJsQR, which runs only when node and jsqr are to hand).
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// Code is the drawn symbol: Size×Size modules, true for dark.
type Code struct {
	Size    int
	Version int
	Mask    int
	mods    [][]bool
	isFunc  [][]bool
}

// Dark reports whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool {
	if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
		return false
	}
	return c.mods[y][x]
}

// Level M's block structure for each version: error correction codewords per
// block, then the blocks of the first group and their data codewords, then the
// second group's.
type blockSpec struct{ ec, n1, d1, n2, d2 int }

var specM = [...]blockSpec{
	{}, // no version 0
	{10, 1, 16, 0, 0},
	{16, 1, 28, 0, 0},
	{26, 1, 44, 0, 0},
	{18, 2, 32, 0, 0},
	{24, 2, 43, 0, 0},
	{16, 4, 27, 0, 0},
	{18, 4, 31, 0, 0},
	{22, 2, 38, 2, 39},
	{22, 3, 36, 2, 37},
	{26, 4, 43, 1, 44},
}

var alignPos = [...][]int{
	{}, {}, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34},
	{6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50},
}

func (s blockSpec) data() int { return s.n1*s.d1 + s.n2*s.d2 }

// ErrTooLong is a text that does not fit in version 10.
var ErrTooLong = errors.New("qr: too long for a version 10 code")

// Encode draws text as the smallest code that holds it.
func Encode(text string) (*Code, error) {
	data := []byte(text)
	ver := 0
	for v := 1; v < len(specM); v++ {
		countBits := 8
		if v >= 10 {
			countBits = 16
		}
		if 4+countBits+8*len(data) <= specM[v].data()*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, ErrTooLong
	}
	spec := specM[ver]

	// The bit stream: mode, count, the bytes, a terminator, padding.
	var bits []bool
	put := func(v uint, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, (v>>uint(i))&1 == 1)
		}
	}
	put(0b0100, 4)
	if ver >= 10 {
		put(uint(len(data)), 16)
	} else {
		put(uint(len(data)), 8)
	}
	for _, b := range data {
		put(uint(b), 8)
	}
	capBits := spec.data() * 8
	for i := 0; i < 4 && len(bits) < capBits; i++ {
		bits = append(bits, false)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	for pad := uint(0xEC); len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	words := make([]byte, len(bits)/8)
	for i, b := range bits {
		if b {
			words[i/8] |= 1 << uint(7-i%8)
		}
	}

	// Split into blocks, add each block's error correction, interleave.
	var blocks, ecs [][]byte
	gen := rsGenerator(spec.ec)
	off := 0
	for g, n := range []int{spec.n1, spec.n2} {
		d := spec.d1
		if g == 1 {
			d = spec.d2
		}
		for i := 0; i < n; i++ {
			blk := words[off : off+d]
			off += d
			blocks = append(blocks, blk)
			ecs = append(ecs, rsRemainder(blk, gen))
		}
	}
	var out []byte
	for i := 0; i < spec.d1 || i < spec.d2; i++ {
		for _, b := range blocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := 0; i < spec.ec; i++ {
		for _, e := range ecs {
			out = append(out, e[i])
		}
	}

	c := newCode(ver)
	c.drawFunctionPatterns()
	c.drawCodewords(out)

	// The mask with the lowest penalty, as the standard asks.
	best, bestScore := 0, -1
	for m := 0; m < 8; m++ {
		c.applyMask(m)
		c.drawFormatBits(m)
		if s := c.penalty(); bestScore < 0 || s < bestScore {
			best, bestScore = m, s
		}
		c.applyMask(m) // XOR again: undone
	}
	c.applyMask(best)
	c.drawFormatBits(best)
	c.Mask = best
	return c, nil
}

func newCode(ver int) *Code {
	size := ver*4 + 17
	c := &Code{Size: size, Version: ver, mods: make([][]bool, size), isFunc: make([][]bool, size)}
	for i := range c.mods {
		c.mods[i] = make([]bool, size)
		c.isFunc[i] = make([]bool, size)
	}
	return c
}

func (c *Code) setFunc(x, y int, dark bool) {
	c.mods[y][x] = dark
	c.isFunc[y][x] = true
}

func (c *Code) drawFunctionPatterns() {
	for i := 0; i < c.Size; i++ {
		c.setFunc(6, i, i%2 == 0)
		c.setFunc(i, 6, i%2 == 0)
	}
	c.drawFinder(3, 3)
	c.drawFinder(c.Size-4, 3)
	c.drawFinder(3, c.Size-4)
	pos := alignPos[c.Version]
	for i, x := range pos {
		for j, y := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue
			}
			c.drawAlignment(x, y)
		}
	}
	// Reserve the format areas (drawn for real once the mask is chosen).
	c.drawFormatBits(0)
	c.drawVersion()
}

func (c *Code) drawFinder(cx, cy int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			x, y := cx+dx, cy+dy
			if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
				continue
			}
			d := max(abs(dx), abs(dy))
			c.setFunc(x, y, d != 2 && d != 4)
		}
	}
}

func (c *Code) drawAlignment(cx, cy int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			c.setFunc(cx+dx, cy+dy, max(abs(dx), abs(dy)) != 1)
		}
	}
}

func (c *Code) drawFormatBits(mask int) {
	// Level M's two bits are 00.
	data := mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return (bits>>uint(i))&1 == 1 }
	for i := 0; i <= 5; i++ {
		c.setFunc(8, i, bit(i))
	}
	c.setFunc(8, 7, bit(6))
	c.setFunc(8, 8, bit(7))
	c.setFunc(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.setFunc(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		c.setFunc(c.Size-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.setFunc(8, c.Size-15+i, bit(i))
	}
	c.setFunc(8, c.Size-8, true)
}

func (c *Code) drawVersion() {
	if c.Version < 7 {
		return
	}
	rem := c.Version
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	bits := c.Version<<12 | rem
	for i := 0; i < 18; i++ {
		dark := (bits>>uint(i))&1 == 1
		a, b := c.Size-11+i%3, i/3
		c.setFunc(a, b, dark)
		c.setFunc(b, a, dark)
	}
}

func (c *Code) drawCodewords(data []byte) {
	i := 0
	for right := c.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < c.Size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				upward := (right+1)&2 == 0
				y := vert
				if upward {
					y = c.Size - 1 - vert
				}
				if !c.isFunc[y][x] && i < len(data)*8 {
					c.mods[y][x] = (data[i>>3]>>uint(7-i&7))&1 == 1
					i++
				}
			}
		}
	}
}

func (c *Code) applyMask(m int) {
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			var inv bool
			switch m {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			case 7:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv && !c.isFunc[y][x] {
				c.mods[y][x] = !c.mods[y][x]
			}
		}
	}
}

// penalty scores the drawn code by the standard's four rules; lower is easier
// for a camera to read.
func (c *Code) penalty() int {
	n := c.Size
	score := 0
	line := func(get func(i, j int) bool) {
		for i := 0; i < n; i++ {
			run := 1
			for j := 1; j < n; j++ {
				if get(i, j) == get(i, j-1) {
					run++
					if run == 5 {
						score += 3
					} else if run > 5 {
						score++
					}
				} else {
					run = 1
				}
			}
			// Finder-like 1:1:3:1:1 runs with four light on one side.
			for j := 0; j+10 < n; j++ {
				pat := []bool{true, false, true, true, true, false, true}
				ok := true
				for k, p := range pat {
					if get(i, j+k) != p {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
				if !get(i, j+7) && !get(i, j+8) && !get(i, j+9) && !get(i, j+10) {
					score += 40
				}
				if j >= 4 && !get(i, j-1) && !get(i, j-2) && !get(i, j-3) && !get(i, j-4) {
					score += 40
				}
			}
		}
	}
	line(func(i, j int) bool { return c.mods[i][j] })
	line(func(i, j int) bool { return c.mods[j][i] })
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c.mods[y][x] {
				dark++
			}
			if y+1 < n && x+1 < n {
				v := c.mods[y][x]
				if c.mods[y][x+1] == v && c.mods[y+1][x] == v && c.mods[y+1][x+1] == v {
					score += 3
				}
			}
		}
	}
	pct := dark * 100 / (n * n)
	score += abs(pct-50) / 5 * 10
	return score
}

// Reed-Solomon over GF(256), polynomial 0x11D.
func gfMul(a, b byte) byte {
	var r byte
	for i := 7; i >= 0; i-- {
		hi := r&0x80 != 0
		r <<= 1
		if hi {
			r ^= 0x1D
		}
		if (b>>uint(i))&1 == 1 {
			r ^= a
		}
	}
	return r
}

func rsGenerator(degree int) []byte {
	res := make([]byte, degree)
	res[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			res[j] = gfMul(res[j], root)
			if j+1 < degree {
				res[j] ^= res[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return res
}

func rsRemainder(data, gen []byte) []byte {
	res := make([]byte, len(gen))
	for _, b := range data {
		f := b ^ res[0]
		copy(res, res[1:])
		res[len(res)-1] = 0
		for i := range res {
			res[i] ^= gfMul(gen[i], f)
		}
	}
	return res
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// Terminal draws the code two rows to a line with half blocks. With colour it
// sets black and white explicitly, so it reads on a dark terminal and a light
// one alike; without, it assumes light text on a dark background (the light
// modules are the drawn ones). quiet is the margin in modules; 4 is the
// standard's, 2 is usually enough on a screen.
func (c *Code) Terminal(colour bool, quiet int) string {
	var sb strings.Builder
	n := c.Size + 2*quiet
	at := func(x, y int) bool { return c.Dark(x-quiet, y-quiet) }
	for y := 0; y < n; y += 2 {
		for x := 0; x < n; x++ {
			top, bot := at(x, y), at(x, y+1)
			if colour {
				fg, bg := 97, 107
				if top {
					fg = 30
				}
				if bot {
					bg = 40
				}
				fmt.Fprintf(&sb, "\x1b[%d;%dm▀", fg, bg)
				continue
			}
			switch {
			case !top && !bot:
				sb.WriteString("█")
			case !top:
				sb.WriteString("▀")
			case !bot:
				sb.WriteString("▄")
			default:
				sb.WriteString(" ")
			}
		}
		if colour {
			sb.WriteString("\x1b[0m")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// SVG draws the code as an SVG picture, scale pixels to a module.
func (c *Code) SVG(scale, quiet int) string {
	n := c.Size + 2*quiet
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges">`, n, n, n*scale, n*scale)
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.mods[y][x] {
				fmt.Fprintf(&sb, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String()
}
