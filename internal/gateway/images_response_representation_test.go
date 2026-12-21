package gateway

import (
	"bytes"
	"net/http"
	"strconv"
	"testing"

	"gpt-load/internal/dialect"
	"gpt-load/internal/execution"
	"gpt-load/internal/platform/redact"
	"gpt-load/internal/protocol"
)

func TestImagesSuccessRepresentationPreservesSignedURL(t *testing.T) {
	t.Parallel()

	body := []byte(`{"created":1,"data":[{"url":"https://cdn.example/image.png?signature=abc123&expires=999"}]}`)
	headers := http.Header{
		"Content-Type":   {"application/json"},
		"Content-Length": {strconv.Itoa(len(body))},
	}
	prepared, err := (&responseProcessor{redactor: redact.New()}).prepareSuccessRepresentation(
		ForwardInput{
			Dialect:         dialect.NewOpenAIResponses(),
			ClientProtocol:  protocol.Protocol("openai-images"),
			Operation:       execution.Operation("images_generate"),
			ExternalModel:   "gpt-image-2",
			UpstreamModelID: "gpt-image-2",
		},
		http.StatusOK,
		headers,
		body,
		nil,
	)
	if err != nil {
		t.Fatalf("prepareSuccessRepresentation() error = %v", err)
	}
	if !bytes.Equal(prepared.downstream, body) {
		t.Fatalf("downstream body = %s, want exact %s", prepared.downstream, body)
	}
}

func TestImagesSuccessRepresentationFailsClosedOnKnownCredential(t *testing.T) {
	t.Parallel()

	const secret = "A"
	body := []byte(`{"created":1,"data":[{"revised_prompt":"` + secret + `"}]}`)
	_, err := (&responseProcessor{redactor: redact.New()}).prepareSuccessRepresentation(
		ForwardInput{
			Dialect:         dialect.NewOpenAIResponses(),
			ClientProtocol:  protocol.Protocol("openai-images"),
			Operation:       execution.Operation("images_generate"),
			ExternalModel:   "gpt-image-2",
			UpstreamModelID: "gpt-image-2",
		},
		http.StatusOK,
		http.Header{"Content-Type": {"application/json"}},
		body,
		[]string{secret},
	)
	if err == nil {
		t.Fatal("prepareSuccessRepresentation() error = nil, want fail closed")
	}
}

func TestImagesSuccessRepresentationIgnoresCredentialCollisionInMediaAndStructure(t *testing.T) {
	t.Parallel()

	secrets := []string{"A", "data", "1"}
	body := []byte(`{"created":1,"model":"provider","data":[{"b64_json":"AAAA","url":"https://cdn.example/image"}]}`)
	prepared, err := (&responseProcessor{redactor: redact.New()}).prepareSuccessRepresentation(
		ForwardInput{
			Dialect:         dialect.NewOpenAIImages(),
			ClientProtocol:  protocol.OpenAIImages,
			Operation:       execution.OperationImagesGenerate,
			ExternalModel:   "public",
			UpstreamModelID: "provider",
		},
		http.StatusOK,
		http.Header{"Content-Type": {"application/json"}},
		body,
		secrets,
	)
	if err != nil {
		t.Fatalf("prepareSuccessRepresentation() error = %v", err)
	}
	for _, value := range [][]byte{
		[]byte(`"model":"public"`),
		[]byte(`"b64_json":"AAAA"`),
		[]byte(`"url":"https://cdn.example/image"`),
	} {
		if !bytes.Contains(prepared.downstream, value) {
			t.Fatalf("downstream body = %s, want %s", prepared.downstream, value)
		}
	}
}

func TestImagesSuccessRepresentationAllowsBodyAboveDefaultLimit(t *testing.T) {
	prefix := []byte(`{"created":1,"data":[{"b64_json":"`)
	suffix := []byte(`"}]}`)
	payloadBytes := int(execution.OpenAIImagesUnaryResponseBodyLimitBytes) - len(prefix) - len(suffix) - 1
	body := make([]byte, 0, payloadBytes+len(prefix)+len(suffix))
	body = append(body, prefix...)
	body = append(body, bytes.Repeat([]byte{'A'}, payloadBytes)...)
	body = append(body, suffix...)
	if got, want := len(body), int(execution.OpenAIImagesUnaryResponseBodyLimitBytes)-1; got != want {
		t.Fatalf("capacity fixture length = %d, want %d", got, want)
	}

	prepared, err := (&responseProcessor{redactor: redact.New()}).prepareSuccessRepresentation(
		ForwardInput{
			Dialect:         dialect.NewOpenAIImages(),
			ClientProtocol:  protocol.OpenAIImages,
			Operation:       execution.OperationImagesGenerate,
			ExternalModel:   "gpt-image-2",
			UpstreamModelID: "gpt-image-2",
		},
		http.StatusOK,
		http.Header{"Content-Type": {"application/json"}},
		body,
		[]string{"sk-capacity-secret"},
	)
	if err != nil {
		t.Fatalf("prepareSuccessRepresentation() error = %v", err)
	}
	if !bytes.Equal(prepared.downstream, body) {
		t.Fatalf("downstream body length = %d, want %d", len(prepared.downstream), len(body))
	}
}

func TestImagesSuccessRepresentationRejectsBodyAboveImagesLimit(t *testing.T) {
	body := bytes.Repeat(
		[]byte{'A'},
		int(execution.OpenAIImagesUnaryResponseBodyLimitBytes)+1,
	)
	_, err := (&responseProcessor{redactor: redact.New()}).prepareSuccessRepresentation(
		ForwardInput{
			Dialect:         dialect.NewOpenAIImages(),
			ClientProtocol:  protocol.OpenAIImages,
			Operation:       execution.OperationImagesGenerate,
			ExternalModel:   "gpt-image-2",
			UpstreamModelID: "gpt-image-2",
		},
		http.StatusOK,
		http.Header{"Content-Type": {"application/json"}},
		body,
		nil,
	)
	if err == nil {
		t.Fatal("prepareSuccessRepresentation() error = nil, want Images size rejection")
	}
}

func TestImagesCredentialScanSkipsOnlyB64JSONStrings(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		body    string
		secrets []string
		want    bool
	}{
		{"secret in b64 payload ignored", `{"data":[{"b64_json":"sk-secret"}]}`, []string{"sk-secret"}, false},
		{"secret in text field detected", `{"data":[{"b64_json":"AAAA","revised_prompt":"sk-secret"}]}`, []string{"sk-secret"}, true},
		{"escaped secret detected", `{"data":[{"revised_prompt":"sk\u002dsecret"}]}`, []string{"sk-secret"}, true},
		{"non-string b64_json is walked", `{"data":[{"b64_json":{"note":"sk-secret"}}]}`, []string{"sk-secret"}, true},
		{"object keys are not scanned", `{"data":[{"sk-secret":"value"}]}`, []string{"sk-secret"}, false},
		{"invalid json falls back to raw scan", `{"data":[{"b64_json":"sk-secret"`, []string{"sk-secret"}, true},
		{"invalid json without secret allowed", `{"data":[`, []string{"sk-secret"}, false},
		{"trailing data falls back to raw scan", `{"data":[]} {"note":"sk-secret"}`, []string{"sk-secret"}, true},
		{"nested arrays and scalars", `{"data":[[1,true,null,"ok"]],"usage":{"total":2}}`, []string{"sk-secret"}, false},
	} {
		if got := imagesCredentialLiteralsRemain([]byte(test.body), test.secrets); got != test.want {
			t.Errorf("%s: imagesCredentialLiteralsRemain() = %v, want %v", test.name, got, test.want)
		}
	}
}
