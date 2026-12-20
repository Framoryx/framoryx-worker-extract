package ffmpeg

import (
	"math/big"
	"strconv"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func (b videoBounds) includes(end time.Duration) bool {
	requested := new(big.Int).Mul(big.NewInt(int64(end)), big.NewInt(b.denominator))
	available := new(big.Int).Mul(big.NewInt(b.end), big.NewInt(b.numerator))
	available.Mul(available, big.NewInt(int64(time.Second)))
	return requested.Cmp(available) <= 0
}

func (b videoBounds) tickAtOrAfter(value time.Duration) (int64, error) {
	requested := new(big.Int).Mul(big.NewInt(int64(value)), big.NewInt(b.denominator))
	tick := new(big.Int).Mul(big.NewInt(b.numerator), big.NewInt(int64(time.Second)))
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(requested, tick, remainder)
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() || quotient.Int64() > 1<<52 {
		return 0, ErrInvalidSource
	}
	return quotient.Int64(), nil
}

func selectionFilter(segment domain.VideoSegment, options domain.ExtractionOptions, bounds videoBounds) (string, error) {
	start, err := bounds.tickAtOrAfter(segment.Start)
	if err != nil {
		return "", err
	}
	end, err := bounds.tickAtOrAfter(segment.End)
	if err != nil {
		return "", err
	}
	expression := "gte(pts," + strconv.FormatInt(start, 10) + ")*lt(pts," + strconv.FormatInt(end, 10) + ")"
	if options.Mode == domain.ExtractionModeSampling {
		bucket, previous, err := samplingBuckets(segment.Start, options.FrameInterval, bounds)
		if err != nil {
			return "", err
		}
		expression += "*if(isnan(prev_selected_pts),1,gt(" + bucket + "," + previous + "))"
	}
	return "setpts=PTS-STARTPTS,select='" + expression + "'", nil
}

func samplingBuckets(start, interval time.Duration, bounds videoBounds) (string, string, error) {
	scale := new(big.Int).Mul(big.NewInt(bounds.numerator), big.NewInt(int64(time.Second)))
	origin := new(big.Int).Mul(big.NewInt(int64(start)), big.NewInt(bounds.denominator))
	spacing := new(big.Int).Mul(big.NewInt(int64(interval)), big.NewInt(bounds.denominator))
	divisor := new(big.Int).GCD(nil, nil, scale, origin)
	divisor.GCD(nil, nil, divisor, spacing)
	scale.Quo(scale, divisor)
	origin.Quo(origin, divisor)
	spacing.Quo(spacing, divisor)
	maximum := big.NewInt(1 << 52)
	product := new(big.Int).Mul(scale, big.NewInt(bounds.end))
	if product.Cmp(maximum) > 0 || origin.Cmp(maximum) > 0 || spacing.Cmp(maximum) > 0 {
		return "", "", ErrResourceLimit
	}
	suffix := "*" + scale.String() + "-" + origin.String() + ")/" + spacing.String() + ")"
	return "floor((pts" + suffix, "floor((prev_selected_pts" + suffix, nil
}
