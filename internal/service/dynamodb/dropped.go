package dynamodb

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// droppedItem is a saved item that was not loaded because another one has the
// same primary key.
type droppedItem struct {
	table string
	// backup is the backup that held the item, nil for an item of a table.
	backup *Backup
	item   Item
}

// reportDroppedItems keeps a copy of the snapshot that still holds the items
// dropped while loading it, then logs each of them.
//
// The snapshot is soon overwritten with the loaded state, so nothing more is
// saved when the copy cannot be written.
func (m *MemoryStorage) reportDroppedItems() {
	if len(m.dropped) == 0 {
		return
	}

	snapshotCopy, err := copySnapshot(m.dataDir)
	if err != nil {
		slog.Error("dynamodb: saving is turned off to keep the only copy of the dropped items",
			"dir", m.dataDir, "error", err)

		m.dataDir = ""
	}

	for _, dropped := range m.dropped {
		dropped.log(snapshotCopy)
	}

	m.dropped = nil
}

// copySnapshot copies the snapshot in dir to a new file, never replacing an
// earlier copy, and returns its path.
func copySnapshot(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, snapshotName+".json")))
	if err != nil {
		return "", fmt.Errorf("failed to read snapshot: %w", err)
	}

	file, err := os.CreateTemp(dir, snapshotName+".json.before-drop-*")
	if err != nil {
		return "", fmt.Errorf("failed to create snapshot copy: %w", err)
	}

	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(file.Name())

		return "", fmt.Errorf("failed to write snapshot copy: %w", err)
	}

	return file.Name(), nil
}

// log reports the item in the DynamoDB JSON that PutItem accepts, naming the
// copy of the snapshot that holds it.
func (d droppedItem) log(snapshotCopy string) {
	data, err := json.Marshal(d.item)
	if err != nil {
		data = []byte(err.Error())
	}

	attrs := []any{"table", d.table, "item", string(data), "snapshot_copy", snapshotCopy}
	if d.backup != nil {
		attrs = append(attrs, "backup", d.backup.Name, "backup_arn", d.backup.ARN)
	}

	slog.Warn("dynamodb: dropped a saved item because another one has the same primary key", attrs...)
}
