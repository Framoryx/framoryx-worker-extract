package ffmpeg_test

import (
	"image"
	"image/color"
)

func undoDisplayRotation(displayed image.Image, rotation int) image.Image {
	degrees := normalizedRotation(rotation)
	if degrees == 0 {
		return displayed
	}
	bounds := displayed.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if degrees != 180 {
		width, height = height, width
	}
	original := image.NewGray(image.Rect(0, 0, width, height))
	for x := range width {
		for y := range height {
			var source image.Point
			switch degrees {
			case 90:
				source = image.Pt(y, width-1-x)
			case 180:
				source = image.Pt(width-1-x, height-1-y)
			case 270:
				source = image.Pt(height-1-y, x)
			default:
				return displayed
			}
			original.SetGray(x, y, color.GrayModel.Convert(displayed.At(bounds.Min.X+source.X, bounds.Min.Y+source.Y)).(color.Gray))
		}
	}
	return original
}
