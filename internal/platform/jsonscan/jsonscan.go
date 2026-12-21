// Package jsonscan provides allocation-free helpers for walking JSON that is
// already known to be valid (typically checked with json.Valid).
package jsonscan

// SkipSpace returns the first index at or after index that is not JSON whitespace.
func SkipSpace(data []byte, index int) int {
	for index < len(data) {
		switch data[index] {
		case ' ', '\t', '\n', '\r':
			index++
		default:
			return index
		}
	}
	return index
}

// StringEnd returns the index just past the JSON string literal starting at start.
func StringEnd(data []byte, start int) (int, bool) {
	if start >= len(data) || data[start] != '"' {
		return start, false
	}
	for index := start + 1; index < len(data); index++ {
		switch data[index] {
		case '\\':
			index++
			if index >= len(data) {
				return len(data), false
			}
		case '"':
			return index + 1, true
		}
	}
	return len(data), false
}

// ValueEnd returns the index just past the JSON value starting at start.
func ValueEnd(data []byte, start int) (int, bool) {
	index := SkipSpace(data, start)
	if index >= len(data) {
		return index, false
	}
	switch data[index] {
	case '"':
		return StringEnd(data, index)
	case '{':
		return objectEnd(data, index)
	case '[':
		return arrayEnd(data, index)
	default:
		begin := index
		for index < len(data) && !isDelimiter(data[index]) {
			index++
		}
		return index, index > begin
	}
}

func objectEnd(data []byte, start int) (int, bool) {
	index := SkipSpace(data, start+1)
	if index < len(data) && data[index] == '}' {
		return index + 1, true
	}
	for index < len(data) {
		if data[index] != '"' {
			return index, false
		}
		keyEnd, ok := StringEnd(data, index)
		if !ok {
			return keyEnd, false
		}
		index = SkipSpace(data, keyEnd)
		if index >= len(data) || data[index] != ':' {
			return index, false
		}
		valueEnd, ok := ValueEnd(data, SkipSpace(data, index+1))
		if !ok {
			return valueEnd, false
		}
		index = SkipSpace(data, valueEnd)
		if index >= len(data) {
			return index, false
		}
		switch data[index] {
		case ',':
			index = SkipSpace(data, index+1)
		case '}':
			return index + 1, true
		default:
			return index, false
		}
	}
	return index, false
}

func arrayEnd(data []byte, start int) (int, bool) {
	index := SkipSpace(data, start+1)
	if index < len(data) && data[index] == ']' {
		return index + 1, true
	}
	for index < len(data) {
		valueEnd, ok := ValueEnd(data, index)
		if !ok {
			return valueEnd, false
		}
		index = SkipSpace(data, valueEnd)
		if index >= len(data) {
			return index, false
		}
		switch data[index] {
		case ',':
			index = SkipSpace(data, index+1)
		case ']':
			return index + 1, true
		default:
			return index, false
		}
	}
	return index, false
}

func isDelimiter(value byte) bool {
	switch value {
	case ',', '}', ']', ' ', '\t', '\n', '\r':
		return true
	}
	return false
}
