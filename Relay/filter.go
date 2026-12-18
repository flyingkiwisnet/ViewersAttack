package main

// Lossless predictor over authorized terrain only. Leave cell headers (including
// reuse markers) untouched. Subtract green, then difference adjacent pixels.
func filterCells(data []byte) []byte {
	out := make([]byte, len(data))
	for i := 0; i < len(data); {
		if i+2 > len(data) {
			return nil
		}
		out[i], out[i+1] = data[i], data[i+1]
		i += 2
		if data[i-1]&128 != 0 {
			continue
		}
		if i+2304 > len(data) {
			return nil
		}
		var r, g, b, a byte
		for end := i + 2304; i < end; i += 4 {
			ng := data[i+1]
			nr, nb, na := data[i]-ng, data[i+2]-ng, data[i+3]
			out[i], out[i+1], out[i+2], out[i+3] = nr-r, ng-g, nb-b, na-a
			r, g, b, a = nr, ng, nb, na
		}
	}
	return out
}
