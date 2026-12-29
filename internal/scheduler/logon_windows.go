package scheduler

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amorphobia/backrun/internal/i18n"
)

// Accept equivalent day/time forms from the scheduler and the MMC editor.
// Calendar months and years cannot be represented as a fixed number of seconds.
var logonDuration = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)(?:\.0+)?S)?)?$`)

func parseLogonDelay(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	badDelay := errors.New(i18n.Text().AppTriggerDelay)
	parts := logonDuration.FindStringSubmatch(raw)
	if parts == nil || raw == "P" || strings.HasSuffix(raw, "T") {
		return 0, badDelay
	}
	var d time.Duration
	for i, unit := range [...]time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
		if parts[i+1] == "" {
			continue
		}
		n, err := strconv.ParseInt(parts[i+1], 10, 64)
		if err != nil || n > int64((math.MaxInt64-d)/unit) {
			return 0, badDelay
		}
		d += time.Duration(n) * unit
	}
	return d, nil
}
