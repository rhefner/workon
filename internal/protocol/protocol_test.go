package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestWriteResponseEmitsStableWrapperJSON(t *testing.T) {
	var out bytes.Buffer
	response := Response{
		Version: Version,
		Action:  ActionCD,
		CWD:     "/tmp/repo/hef/branch",
		Message: "created worktree",
	}

	if err := WriteResponse(&out, response); err != nil {
		t.Fatalf("WriteResponse returned error: %v", err)
	}

	var decoded Response
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("response is not valid JSON: %v\n%s", err, out.String())
	}

	if decoded != response {
		t.Fatalf("decoded response mismatch\nwant: %#v\n got: %#v", response, decoded)
	}
	if out.Bytes()[len(out.Bytes())-1] != '\n' {
		t.Fatalf("response should end with newline, got %q", out.String())
	}
}

func TestExitCodeForResponseRequiresCDActionAndCWD(t *testing.T) {
	tests := []struct {
		name     string
		response Response
		want     int
	}{
		{
			name:     "cd action with cwd",
			response: Response{Version: Version, Action: ActionCD, CWD: "/tmp/repo"},
			want:     ExitCD,
		},
		{
			name:     "cd action without cwd is normal success",
			response: Response{Version: Version, Action: ActionCD},
			want:     ExitOK,
		},
		{
			name:     "none action",
			response: Response{Version: Version, Action: ActionNone},
			want:     ExitOK,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ExitCodeForResponse(test.response); got != test.want {
				t.Fatalf("ExitCodeForResponse() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestCancelAndErrorExitCodesAreStable(t *testing.T) {
	if ExitCancel != 20 {
		t.Fatalf("ExitCancel = %d, want 20", ExitCancel)
	}
	if ExitError != 1 {
		t.Fatalf("ExitError = %d, want 1", ExitError)
	}
}
