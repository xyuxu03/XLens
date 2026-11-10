package icp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
)

// SolveSlider locates the square gap in the background image and returns its
// horizontal offset in original-image pixels.
//
// The background is downscaled 2x and colors are quantized to 4 levels, then
// connected same-color components are scored by squareness and density. The
// slider notch is a compact, solid square, so it stands out from photographic
// texture even when its color is not globally frequent.
func SolveSlider(smallB64, bigB64 string) (int, error) {
	small, err := decodeImage(smallB64)
	if err != nil {
		return 0, err
	}
	big, err := decodeImage(bigB64)
	if err != nil {
		return 0, err
	}
	sb := small.Bounds()
	bb := big.Bounds()
	if sb.Dx() == 0 || sb.Dy() == 0 || bb.Dx() < 4 || bb.Dy() < 4 {
		return 0, errors.New("slider image is empty")
	}
	w, h := bb.Dx()/2, bb.Dy()/2
	if w < 4 || h < 4 {
		return 0, errors.New("slider image is too small")
	}
	colorID := make([]int32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := big.At(bb.Min.X+x*2, bb.Min.Y+y*2).RGBA()
			colorID[y*w+x] = int32((r>>8)&0xFC) | int32((g>>8)&0xFC)<<8 | int32((b>>8)&0xFC)<<16
		}
	}

	// Expected notch side at the downscaled resolution (the slider piece and
	// the gap are the same size in the MIIT captcha pair).
	expected := float64(min(sb.Dx(), sb.Dy())) / 2
	minSide := int(math.Max(4, expected*0.45))
	maxSide := int(math.Max(float64(minSide)+2, expected*1.8))

	visited := make([]bool, w*h)
	stack := make([]int, 0, 4096)
	bestArea, bestX := 0, -1
	for start := 0; start < len(colorID); start++ {
		if visited[start] {
			continue
		}
		c := colorID[start]
		visited[start] = true
		stack = stack[:0]
		stack = append(stack, start)
		minX, maxX := start%w, start%w
		minY, maxY := start/w, start/w
		area := 0
		for len(stack) > 0 {
			idx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			area++
			x, y := idx%w, idx/w
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
			if x > 0 && !visited[idx-1] && colorID[idx-1] == c {
				visited[idx-1] = true
				stack = append(stack, idx-1)
			}
			if x < w-1 && !visited[idx+1] && colorID[idx+1] == c {
				visited[idx+1] = true
				stack = append(stack, idx+1)
			}
			if y > 0 && !visited[idx-w] && colorID[idx-w] == c {
				visited[idx-w] = true
				stack = append(stack, idx-w)
			}
			if y < h-1 && !visited[idx+w] && colorID[idx+w] == c {
				visited[idx+w] = true
				stack = append(stack, idx+w)
			}
		}
		bw, bh := maxX-minX+1, maxY-minY+1
		if bw < minSide || bh < minSide || bw > maxSide || bh > maxSide {
			continue
		}
		ratio := float64(bw) / float64(bh)
		if ratio <= 0.7 || ratio >= 1.4 {
			continue
		}
		density := float64(area) / float64(bw*bh)
		if density < 0.88 {
			continue
		}
		if minX*2 <= sb.Dx()/4 {
			continue
		}
		score := int(density * 1000 * float64(area))
		if score > bestArea {
			bestArea = score
			bestX = minX
		}
	}
	if bestX < 0 {
		return 0, errors.New("slider gap not found")
	}
	offset := bestX * 2
	if offset <= 0 || offset >= bb.Dx() {
		return 0, errors.New("slider offset out of range")
	}
	return offset, nil
}

func decodeImage(b64 string) (image.Image, error) {
	s := strings.TrimSpace(b64)
	if i := strings.Index(s, ","); strings.HasPrefix(s, "data:") && i >= 0 {
		s = s[i+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return img, nil
}
