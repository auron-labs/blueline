package editor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/apptest"
)

func TestOfferRepairEscapesQuotesOnlyWhenAsked(t *testing.T) {
	const broken = `{"version":"1","children":[{"id":"t","type":"text","content":"Edit route "coder""}]}`
	openErr := errors.New("open failed")
	for _, tc := range []struct {
		name   string
		button int
		want   error
		fixed  bool
	}{
		{"repair", 0, nil, true},
		{"cancel", 1, openErr, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "Home.ble")
			if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
				t.Fatal(err)
			}
			apptest.Reset()
			apptest.AnswerMessage(mygo.MessageResult{Button: tc.button})
			if err := offerRepair(path, openErr); !errors.Is(err, tc.want) {
				t.Fatalf("offerRepair = %v, want %v", err, tc.want)
			}
			if dialogs := apptest.Dialogs(); len(dialogs) != 1 || dialogs[0].Message == nil || dialogs[0].Message.Message != "Repair Home.ble?" {
				t.Fatalf("dialogs = %+v", dialogs)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if fixed := string(data) != broken; fixed != tc.fixed {
				t.Fatalf("file rewritten = %v, want %v: %s", fixed, tc.fixed, data)
			}
			backups, _ := filepath.Glob(path + ".bak-*")
			if (len(backups) == 1) != tc.fixed {
				t.Fatalf("backups = %v", backups)
			}
		})
	}
}

func TestOfferRepairLeavesOtherFailuresAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Home.ble")
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	openErr := errors.New("open failed")
	apptest.Reset()
	if err := offerRepair(path, openErr); !errors.Is(err, openErr) || len(apptest.Dialogs()) != 0 {
		t.Fatalf("offerRepair = %v with dialogs %+v, want the open error and no question", err, apptest.Dialogs())
	}
}
