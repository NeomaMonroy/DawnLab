package main

import "errors"

func lz40Decode(d []byte) ([]byte, error) {
	if len(d) < 4 || d[0] != 0x40 {
		return nil, errors.New("not lz40")
	}
	size := int(d[1]) | int(d[2])<<8 | int(d[3])<<16
	out := make([]byte, 0, size)
	p := 4
	var mask, flags byte
	for len(out) < size {
		mask >>= 1
		if mask == 0 {
			if p >= len(d) {
				return nil, errors.New("lz40 truncated")
			}
			flags = byte(-int(d[p]))
			p++
			mask = 0x80
		}
		if flags&mask == 0 {
			if p >= len(d) {
				return nil, errors.New("lz40 truncated")
			}
			out = append(out, d[p])
			p++
			continue
		}
		if p+1 >= len(d) {
			return nil, errors.New("lz40 truncated")
		}
		v := int(d[p]) | int(d[p+1])<<8
		p += 2
		ln := v & 0xF
		disp := v >> 4
		if ln == 0 {
			ln = int(d[p]) + 0x10
			p++
		} else if ln == 1 {
			ln = (int(d[p]) | int(d[p+1])<<8) + 0x110
			p += 2
		}
		if disp == 0 || disp > len(out) {
			return nil, errors.New("lz40 bad ref")
		}
		for i := 0; i < ln; i++ {
			out = append(out, out[len(out)-disp])
		}
	}
	return out[:size], nil
}

func lz40Encode(src []byte) []byte {
	n := len(src)
	const win = 4095
	const maxLen = 0xFFFF + 0x110
	ml := make([]int32, n)
	md := make([]int32, n)
	head := make(map[uint32]int32)
	prev := make([]int32, n)
	d2 := make([]int32, n)
	last2 := make([]int32, 65536)
	for k := range last2 {
		last2[k] = -1
	}
	for i := 0; i+1 < n; i++ {
		h := int(src[i]) | int(src[i+1])<<8
		if p := last2[h]; p >= 0 && i-int(p) <= win {
			d2[i] = int32(i - int(p))
		}
		last2[h] = int32(i)
	}
	for i := 0; i < n; i++ {
		prev[i] = -1
		if i+2 >= n {
			continue
		}
		h := uint32(src[i]) | uint32(src[i+1])<<8 | uint32(src[i+2])<<16
		j, ok := head[h]
		best, bd := 0, 0
		tries := 0
		if ok {
			for j >= 0 && i-int(j) <= win && tries < 512 {
				jj := int(j)
				l := 0
				for i+l < n && l < maxLen && src[jj+l] == src[i+l] {
					l++
				}
				if l > best {
					best, bd = l, i-jj
					if l > 2000 {
						break
					}
				}
				j = prev[jj]
				tries++
			}
			prev[i] = head[h]
		}
		head[h] = int32(i)
		ml[i] = int32(best)
		md[i] = int32(bd)
	}
	cost := make([]int64, n+1)
	choice := make([]int32, n+1)
	mcost := func(l int) int64 {
		switch {
		case l <= 15:
			return 17
		case l <= 0x10F:
			return 25
		}
		return 33
	}
	for i := n - 1; i >= 0; i-- {
		cost[i] = cost[i+1] + 9
		choice[i] = 1
		m := int(ml[i])
		if d2[i] > 0 && i+2 <= n {
			c := int64(17) + cost[i+2]
			if c < cost[i] {
				cost[i] = c
				choice[i] = -2
			}
		}
		if m >= 3 {
			lim := m
			if lim > 0x10F {
				lim = 0x10F
			}
			for l := 3; l <= lim; l++ {
				c := mcost(l) + cost[i+l]
				if c < cost[i] {
					cost[i] = c
					choice[i] = int32(-l)
				}
			}
			if m > 0x10F {
				c := mcost(m) + cost[i+m]
				if c < cost[i] {
					cost[i] = c
					choice[i] = int32(-m)
				}
			}
		}
	}
	out := []byte{0x40, byte(n), byte(n >> 8), byte(n >> 16)}
	i := 0
	ended := false
	for !ended {
		flagPos := len(out)
		out = append(out, 0)
		var f byte
		for b := 0; b < 8; b++ {
			if i >= n {
				f |= 0x80 >> uint(b)
				out = append(out, 0, 0)
				ended = true
				break
			}
			c := int(choice[i])
			if c > 0 {
				out = append(out, src[i])
				i++
				continue
			}
			l := -c
			d := int(md[i])
			if l == 2 {
				d = int(d2[i])
			}
			f |= 0x80 >> uint(b)
			switch {
			case l <= 15:
				v := d<<4 | l
				out = append(out, byte(v), byte(v>>8))
			case l <= 0x10F:
				v := d << 4
				out = append(out, byte(v), byte(v>>8), byte(l-0x10))
			default:
				v := d<<4 | 1
				e := l - 0x110
				out = append(out, byte(v), byte(v>>8), byte(e), byte(e>>8))
			}
			i += l
		}
		out[flagPos] = byte(-int(f))
	}
	return out
}
