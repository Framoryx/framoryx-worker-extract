package ffmpeg_test

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
)

const cellWidth = frameWidth / indexBits

func indexedFrame(index int) *image.Gray {
	picture := image.NewGray(image.Rect(0, 0, frameWidth, frameHeight))
	for bit := range indexBits {
		set := index&(1<<bit) != 0
		for x := bit * cellWidth; x < (bit+1)*cellWidth; x++ {
			for y := range frameHeight {
				upper := y < frameHeight/2
				value := uint8(0)
				if set == upper {
					value = 255
				}
				picture.SetGray(x, y, color.Gray{Y: value})
			}
		}
	}
	return picture
}

func frameIndex(picture image.Image) (int, error) {
	bounds := picture.Bounds()
	if bounds.Dx() != frameWidth || bounds.Dy() != frameHeight {
		return 0, fmt.Errorf("dimensões %dx%d, esperado %dx%d", bounds.Dx(), bounds.Dy(), frameWidth, frameHeight)
	}
	index := 0
	for bit := range indexBits {
		x0 := bounds.Min.X + bit*cellWidth + cellWidth/4
		upper := averageLuma(picture, x0, bounds.Min.Y+frameHeight/8, cellWidth/2, frameHeight/4)
		lower := averageLuma(picture, x0, bounds.Min.Y+frameHeight*5/8, cellWidth/2, frameHeight/4)
		switch {
		case upper > 192 && lower < 64:
			index |= 1 << bit
		case upper < 64 && lower > 192:
		default:
			return 0, fmt.Errorf("bit %d ambíguo (luminâncias %d e %d)", bit, upper, lower)
		}
	}
	return index, nil
}

func averageLuma(picture image.Image, x0, y0, width, height int) int {
	total := 0
	for x := x0; x < x0+width; x++ {
		for y := y0; y < y0+height; y++ {
			total += int(color.GrayModel.Convert(picture.At(x, y)).(color.Gray).Y)
		}
	}
	return total / (width * height)
}

func encodePNG(writer io.Writer, picture image.Image) error {
	return png.Encode(writer, picture)
}
