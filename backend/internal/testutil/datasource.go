package testutil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

var dsMu sync.Mutex

// RecordDataSource appends a data source usage record into $AC_RUN_DIR/data-sources.jsonl
// as required by bdd-acceptance/ac_trace.py. No-op when AC_RUN_DIR is unset.
func RecordDataSource(caseID, testID, mode, detail string) error {
	runDir := os.Getenv("AC_RUN_DIR")
	if runDir == "" {
		return nil
	}
	row, err := json.Marshal(map[string]string{
		"case":   caseID,
		"test":   testID,
		"mode":   mode,
		"detail": detail,
	})
	if err != nil {
		return err
	}
	dsMu.Lock()
	defer dsMu.Unlock()

	f, err := os.OpenFile(filepath.Join(runDir, "data-sources.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(row, '\n'))
	return err
}
