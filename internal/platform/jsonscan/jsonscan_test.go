package jsonscan

import (
	"encoding/json"
	"testing"
)

func TestValueEndMatchesJSONValueSpan(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"created":1,"data":[{"b64_json":"QQ==","revised_prompt":"a \"cat\" \\ \u4e16"}],"usage":{"input_tokens":10}}`,
		`[1, -2.5e3, true, false, null, "str\"ing", {"a":[{}]}]`,
		`  { "model" : "x" , "data" : [ ] }  `,
		`"escaped\\\"quote"`,
		`-12.5e+2`,
		`true`,
	} {
		end, ok := ValueEnd([]byte(body), 0)
		if !ok {
			t.Fatalf("ValueEnd(%q) failed", body)
		}
		if !json.Valid([]byte(body[:end])) || SkipSpace([]byte(body), end) != len(body) {
			t.Fatalf("ValueEnd(%q) = %d, want the whole value span", body, end)
		}
		if !json.Valid([]byte(body)) {
			t.Fatalf("fixture %q is not valid JSON", body)
		}
	}
}

func TestStringEndSkipsEscapedQuotesAndBackslashes(t *testing.T) {
	t.Parallel()

	data := []byte(`"a\"b\\c\u4e16" tail`)
	end, ok := StringEnd(data, 0)
	if !ok || string(data[:end]) != `"a\"b\\c\u4e16"` {
		t.Fatalf("StringEnd() = %d, %v, %q", end, ok, data[:end])
	}
	if _, ok := StringEnd(data, 1); ok {
		t.Fatal("StringEnd() accepted a non-string start")
	}
	if _, ok := StringEnd([]byte(`"unterminated`), 0); ok {
		t.Fatal("StringEnd() accepted an unterminated string")
	}
}

func TestValueEndRejectsNonValueStarts(t *testing.T) {
	t.Parallel()

	if _, ok := ValueEnd([]byte(`   `), 0); ok {
		t.Fatal("ValueEnd() accepted whitespace only")
	}
	if _, ok := ValueEnd([]byte(`}]`), 0); ok {
		t.Fatal("ValueEnd() accepted a delimiter start")
	}
	if _, ok := ValueEnd([]byte(`{"a":}`), 0); ok {
		t.Fatal("ValueEnd() accepted a malformed object")
	}
}
