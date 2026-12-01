package parity

// Arithmetic in GF(2^8) with the polynomial x^8+x^4+x^3+x^2+1 (0x11d), as
// in Reed-Solomon codes: adding is XOR, multiplying uses log tables.

var gfExp [512]byte
var gfLog [256]byte

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func gfInv(a byte) byte {
	if a == 0 {
		panic("parity: inverse of zero")
	}
	return gfExp[255-int(gfLog[a])]
}

// mulAdd does dst ^= c·src, byte by byte, through a table of c's products.
func mulAdd(dst, src []byte, c byte) {
	if c == 0 {
		return
	}
	var t [256]byte
	for i := 1; i < 256; i++ {
		t[i] = gfMul(c, byte(i))
	}
	n := len(src)
	if len(dst) < n {
		n = len(dst)
	}
	dst, src = dst[:n], src[:n]
	for i, s := range src {
		dst[i] ^= t[s]
	}
}

// cauchy is the coefficient of data piece k in repair piece j: 1/(x_j+y_k)
// with x_j = j and y_k = M+k, all distinct, so every square part of the
// matrix can be inverted (any M lost pieces can be rebuilt).
func cauchy(j, k, m int) byte { return gfInv(byte(j) ^ byte(m+k)) }

// invert inverts a small square matrix over GF(2^8) (Gauss-Jordan).
func invert(a [][]byte) ([][]byte, bool) {
	n := len(a)
	m := make([][]byte, n)
	for i := range a {
		m[i] = make([]byte, 2*n)
		copy(m[i], a[i])
		m[i][n+i] = 1
	}
	for col := 0; col < n; col++ {
		p := -1
		for r := col; r < n; r++ {
			if m[r][col] != 0 {
				p = r
				break
			}
		}
		if p < 0 {
			return nil, false
		}
		m[col], m[p] = m[p], m[col]
		inv := gfInv(m[col][col])
		for c := range m[col] {
			m[col][c] = gfMul(m[col][c], inv)
		}
		for r := 0; r < n; r++ {
			if r != col && m[r][col] != 0 {
				f := m[r][col]
				for c := range m[r] {
					m[r][c] ^= gfMul(f, m[col][c])
				}
			}
		}
	}
	out := make([][]byte, n)
	for i := range m {
		out[i] = m[i][n:]
	}
	return out, true
}
