package forecast

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestClassifyProviderAndGowxCodes(t *testing.T) {
	info := Classify(OpErr(ErrMissingZIP, "", "", "ZIP is required", nil))
	if info.Code != CodeMissingZIP || info.Hint != "Ask for a 5-digit US ZIP code." {
		t.Fatalf("info = %+v", info)
	}

	info = Classify(OpErr(ErrMissingCountry, "", "", "missing required flag -country", nil))
	if info.Code != CodeMissingCountry || info.Retryable {
		t.Fatalf("missing country = %+v", info)
	}

	remote := &RemoteError{Info: ErrorInfo{Code: CodeInvalidZIP, Message: "bad zip", Hint: "Ask for a 5-digit US ZIP code.", Input: "abcde"}}
	info = Classify(remote)
	if info != remote.Info {
		t.Fatalf("passthrough = %+v", info)
	}

	var buf bytes.Buffer
	WriteJSONError(&buf, remote)
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Code != CodeInvalidZIP {
		t.Fatalf("json = %+v", env)
	}

	if !errors.Is(OpErr(ErrInvalidZIP, "", "x", "bad", nil), ErrInvalidZIP) {
		t.Fatal("sentinel")
	}
}
