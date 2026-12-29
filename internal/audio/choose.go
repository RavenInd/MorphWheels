package audio

import (
	"fmt"
	"strconv"
	"strings"
)

func chooseOutput(s string, ids []string) (string, error) {
	n, e := strconv.Atoi(strings.TrimSpace(s))
	if e != nil || n < 0 || n > len(ids) {
		return "", fmt.Errorf("invalid output number")
	}
	if n == 0 {
		return "", nil
	}
	if ids[n-1] == "" {
		return "", fmt.Errorf("missing device ID")
	}
	return ids[n-1], nil
}
