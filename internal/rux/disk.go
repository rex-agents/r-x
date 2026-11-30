package rux

import "os"

func homeDisk() (total, free uint64) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/"
	}
	return diskSpace(home)
}

// diskTone is how worrying a volume's free space is: under 10 GB or 5% is a warning, under
// 3 GB an error.
func diskTone(total, free uint64) string {
	switch {
	case total == 0:
		return ""
	case free < 3<<30:
		return "error"
	case free < 10<<30 || free*20 < total:
		return "warn"
	}
	return "green"
}
