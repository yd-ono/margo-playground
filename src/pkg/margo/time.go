package margo

import "time"

// fixed timestamp for deterministic archives
var time_zero = time.Unix(0, 0).UTC()
