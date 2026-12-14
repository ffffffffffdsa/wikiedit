package dcinside

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"testing"
)

func TestStitchCapture(t *testing.T) {
	for _, height := range []int{1, captureTileHeight, captureTileHeight + 1, PartHeight, PartHeight + 37} {
		t.Run(strconv.Itoa(height), func(t *testing.T) {
			next := 0
			data, err := stitchCapture(height, func(offset, h int) ([]byte, error) {
				if offset != next || h > captureTileHeight {
					t.Fatalf("누락·중복 구간: offset=%d h=%d next=%d", offset, h, next)
				}
				next += h
				tile := image.NewRGBA(image.Rect(0, 0, ImageWidth, h))
				for y := 0; y < h; y++ {
					for x := 0; x < ImageWidth; x++ {
						tile.SetRGBA(x, y, rowColor(offset+y))
					}
				}
				var buf bytes.Buffer
				err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, tile)
				return buf.Bytes(), err
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if got.Bounds() != image.Rect(0, 0, ImageWidth, height) || next != height {
				t.Fatalf("잘못된 출력 크기: %v, captured=%d", got.Bounds(), next)
			}
			for y := 0; y < height; y++ {
				if actual := color.RGBAModel.Convert(got.At(ImageWidth/2, y)).(color.RGBA); actual != rowColor(y) {
					t.Fatalf("%d번째 행 누락·중복: %v", y, actual)
				}
			}
		})
	}
}

func rowColor(y int) color.RGBA { return color.RGBA{R: uint8(y), G: uint8(y >> 8), B: 71, A: 255} }

func TestStitchCaptureFailure(t *testing.T) {
	sentinel := errors.New("capture failed")
	if _, err := stitchCapture(1, func(int, int) ([]byte, error) { return nil, sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("캡처 오류 유실: %v", err)
	}
	if _, err := stitchCapture(1, func(int, int) ([]byte, error) {
		var b bytes.Buffer
		_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2)))
		return b.Bytes(), nil
	}); err == nil {
		t.Fatal("잘못된 크기를 허용함")
	}
}
