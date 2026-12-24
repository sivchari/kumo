package dynamodb

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"
)

const (
	testKeyTable  = "keys"
	testKeyHash   = "pk"
	testKeyRange  = "sk"
	testKeyMarker = "v"

	testRestoredKeyTable = "restored-keys"
)

// newKeyTable creates a table with a hash key of hashType and, unless
// rangeType is empty, a range key.
func newKeyTable(t *testing.T, s *MemoryStorage, hashType, rangeType string) {
	t.Helper()

	req := &CreateTableRequest{
		TableName:            testKeyTable,
		BillingMode:          billingModePayPerRequest,
		KeySchema:            []KeySchemaElement{{AttributeName: testKeyHash, KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: testKeyHash, AttributeType: hashType}},
	}

	if rangeType != "" {
		req.KeySchema = append(req.KeySchema, KeySchemaElement{AttributeName: testKeyRange, KeyType: keyTypeRange})
		req.AttributeDefinitions = append(req.AttributeDefinitions,
			AttributeDefinition{AttributeName: testKeyRange, AttributeType: rangeType})
	}

	if _, err := s.CreateTable(t.Context(), req); err != nil {
		t.Fatalf("CreateTable() error = %v", err)
	}
}

func putKeyItem(t *testing.T, s *MemoryStorage, item Item) {
	t.Helper()

	if _, err := s.PutItem(t.Context(), testKeyTable, item, false, ConditionInput{}); err != nil {
		t.Fatalf("PutItem(%v) error = %v", item, err)
	}
}

// markerOf returns the marker of the item stored under key, or "" without one.
func markerOf(t *testing.T, s *MemoryStorage, table string, key Item) string {
	t.Helper()

	item, err := s.GetItem(t.Context(), table, key)
	if err != nil {
		t.Fatalf("GetItem(%v) error = %v", key, err)
	}

	if item == nil {
		return ""
	}

	return *item[testKeyMarker].S
}

func binaryKey(b byte) Item { return Item{testKeyHash: {B: []byte{b}}} }

func TestSerializeKey_DifferentKeysStayDifferent(t *testing.T) {
	t.Parallel()

	table := &Table{KeySchema: []KeySchemaElement{
		{AttributeName: testKeyHash, KeyType: keyTypeHash},
		{AttributeName: testKeyRange, KeyType: keyTypeRange},
	}}
	str := func(hash, sort string) Item { return Item{testKeyHash: {S: &hash}, testKeyRange: {S: &sort}} }
	bin := func(hash, sort []byte) Item { return Item{testKeyHash: {B: hash}, testKeyRange: {B: sort}} }

	tests := []struct {
		name string
		a, b Item
	}{
		{"invalid UTF-8 hash", bin([]byte{0xfe}, []byte{1}), bin([]byte{0xff}, []byte{1})},
		{"invalid UTF-8 range", bin([]byte{1}, []byte{0xfe}), bin([]byte{1}, []byte{0xff})},
		{"separator in a string", str("a|S:b", "c"), str("a", "b|S:c")},
		{"escape before the separator", str(`a\`, "b"), str(`a\|S:b`, "")},
		{"separator in binary", bin([]byte("a|B:b"), []byte("c")), bin([]byte("a"), []byte("b|B:c"))},
	}

	s := &MemoryStorage{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			a, b := s.serializeKey(table, tt.a), s.serializeKey(table, tt.b)
			if a == b {
				t.Errorf("both keys are %q", a)
			}

			if !utf8.ValidString(a) || !utf8.ValidString(b) {
				t.Errorf("keys %q and %q are not both valid UTF-8", a, b)
			}
		})
	}
}

func TestMemoryStorage_BinaryKeysSurviveReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	newKeyTable(t, s, "B", "")
	putKeyItem(t, s, Item{testKeyHash: {B: []byte{0xfe}}, testKeyMarker: {S: new("fe")}})
	putKeyItem(t, s, Item{testKeyHash: {B: []byte{0xff}}, testKeyMarker: {S: new("ff")}})

	backup, err := s.CreateBackup(t.Context(), testKeyTable, "binary")
	if err != nil {
		t.Fatalf("CreateBackup() error = %v", err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reloaded := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = reloaded.Close() })

	if _, err := reloaded.RestoreTableFromBackup(t.Context(), &RestoreTableFromBackupRequest{
		BackupArn: backup.BackupArn, TargetTableName: testRestoredKeyTable,
	}); err != nil {
		t.Fatalf("RestoreTableFromBackup() error = %v", err)
	}

	for _, table := range []string{testKeyTable, testRestoredKeyTable} {
		if got := markerOf(t, reloaded, table, binaryKey(0xfe)); got != "fe" {
			t.Errorf("%s: item 0xfe = %q, want fe", table, got)
		}

		if got := markerOf(t, reloaded, table, binaryKey(0xff)); got != "ff" {
			t.Errorf("%s: item 0xff = %q, want ff", table, got)
		}
	}
}

// writeSnapshotOfItems saves a data directory holding the given items, under
// the given names, in one table and in one backup of it.
func writeSnapshotOfItems(t *testing.T, hashType string, items map[string]Item) string {
	t.Helper()

	table := &Table{
		Name:                 testKeyTable,
		KeySchema:            []KeySchemaElement{{AttributeName: testKeyHash, KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: testKeyHash, AttributeType: hashType}},
		TableStatus:          statusActive,
	}

	data, err := json.Marshal(&MemoryStorage{
		Tables:  map[string]*tableData{testKeyTable: {Table: table, Items: items}},
		Backups: map[string]*Backup{"backup": {ARN: "backup", Name: "nightly", Source: table, Items: items}},
	})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dynamodb.json"), data, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	return dir
}

func TestMemoryStorage_LoadsBinaryKeysOfEarlierVersion(t *testing.T) {
	t.Parallel()

	// Earlier versions named an item "B:" followed by the bytes of its key.
	dir := writeSnapshotOfItems(t, "B", map[string]Item{
		"B:\xfe": {testKeyHash: {B: []byte{0xfe}}, testKeyMarker: {S: new("fe")}},
		"B:\xff": {testKeyHash: {B: []byte{0xff}}, testKeyMarker: {S: new("ff")}},
		"B:a":    {testKeyHash: {B: []byte("a")}, testKeyMarker: {S: new("a")}},
	})

	s := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s.Close() })

	for b, want := range map[byte]string{0xfe: "fe", 0xff: "ff", 'a': "a"} {
		if got := markerOf(t, s, testKeyTable, binaryKey(b)); got != want {
			t.Errorf("item %#x = %q, want %q", b, got, want)
		}
	}

	if got := len(s.Backups["backup"].Items); got != 3 {
		t.Errorf("backup holds %d items, want 3", got)
	}
}

func TestCanonicalNumber(t *testing.T) {
	t.Parallel()

	tests := []struct{ in, want string }{
		{"1", "1"},
		{"1.0", "1"},
		{"+1", "1"},
		{"007.250", "7.25"},
		{"-0.50", "-0.5"},
		{"-0.0", "0"},
		{"0e999", "0"},
		{".5", "0.5"},
		{"5.", "5"},
		{"1E+3", "1000"},
		{"15e-4", "0.0015"},
		{"1.2345678901234567890123456789012345678", "1.2345678901234567890123456789012345678"},
		{"12345678901234567890123456789012345678e2", "1234567890123456789012345678901234567800"},
		// Not numbers DynamoDB can store, so left as they are.
		{"", ""},
		{"1.0.0", "1.0.0"},
		{"1e126", "1e126"},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()

			if got := canonicalNumber(tt.in); got != tt.want {
				t.Errorf("canonicalNumber(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestAttributeValueUnmarshal_CanonicalNumbers(t *testing.T) {
	t.Parallel()

	var av AttributeValue
	if err := json.Unmarshal([]byte(`{"M":{"a":{"N":"1.0"},"b":{"L":[{"NS":["2.50","03"]}]}}}`), &av); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	got, err := json.Marshal(av)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	if want := `{"M":{"a":{"N":"1"},"b":{"L":[{"NS":["2.5","3"]}]}}}`; string(got) != want {
		t.Errorf("value = %s, want %s", got, want)
	}
}

func TestMemoryStorage_NumberKeysCompareByValue(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")

	t.Cleanup(func() { _ = s.Close() })
	newKeyTable(t, s, "N", "")

	putKeyItem(t, s, Item{testKeyHash: {N: new("1")}, testKeyMarker: {S: new("first")}})
	putKeyItem(t, s, Item{testKeyHash: {N: new("1.0")}, testKeyMarker: {S: new("second")}})

	if got := markerOf(t, s, testKeyTable, Item{testKeyHash: {N: new("10e-1")}}); got != "second" {
		t.Errorf("item 10e-1 = %q, want second", got)
	}

	if got := len(s.Tables[testKeyTable].Items); got != 1 {
		t.Errorf("table holds %d items, want 1", got)
	}
}

func TestMemoryStorage_LoadsNumberKeysThatNowCollide(t *testing.T) {
	t.Parallel()

	item := func(n, marker string) Item {
		return Item{testKeyHash: {N: &n}, testKeyMarker: {S: &marker}}
	}

	// Earlier versions kept every spelling of a number as an item of its own.
	dir := writeSnapshotOfItems(t, "N", map[string]Item{
		"N:1":    item("1", "one"),
		"N:1.0":  item("1.0", "one point zero"),
		"N:2.0":  item("2.0", "two point zero"),
		"N:2":    item("2", "two"),
		"N:3.00": item("3.00", "three point zero zero"),
		"N:3.0":  item("3.0", "three point zero"),
		"N:4.0":  item("4.0", "four"),
	})

	s := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s.Close() })

	// The canonical spelling wins, otherwise the first saved name.
	for n, want := range map[string]string{"1": "one", "2": "two", "3": "three point zero", "4": "four"} {
		if got := markerOf(t, s, testKeyTable, Item{testKeyHash: {N: &n}}); got != want {
			t.Errorf("item %s = %q, want %q", n, got, want)
		}
	}

	if got := len(s.Tables[testKeyTable].Items); got != 4 {
		t.Errorf("table holds %d items, want 4", got)
	}

	if got := s.Backups["backup"].Source.ItemCount; got != 4 {
		t.Errorf("backup ItemCount = %d, want 4", got)
	}
}

// The names of earlier versions are not this version's keys when the key also
// has a binary part or a string with a separator, so only the spelling of the
// number tells which item was saved canonically.
func TestRekeyItems_PrefersCanonicalNumberSpelling(t *testing.T) {
	t.Parallel()

	num := func(n string) AttributeValue { return AttributeValue{N: &n} }
	str := func(s string) AttributeValue { return AttributeValue{S: &s} }
	bin := AttributeValue{B: []byte{0xfe}}

	tests := []struct {
		name                string
		hash, sort          AttributeValue
		canonical, spelling string
	}{
		{"number then binary", num("1"), bin, "N:1|B:\xfe", "N:+1|B:\xfe"},
		{"binary then number", bin, num("1"), "B:\xfe|N:1", "B:\xfe|N:01"},
		{"string with a separator then number", str("a|b"), num("1"), "S:a|b|N:1", "S:a|b|N:01"},
		{"number then string with a backslash", num("1"), str(`a\`), `N:1|S:a\`, `N:+1|S:a\`},
		{"string looking like the number part", str("a|N:1"), num("2"), "S:a|N:1|N:2", "S:a|N:1|N:02"},
		{"two numbers", num("1"), num("2"), "N:1|N:2", "N:1|N:02"},
		{"repeated name", num("1"), bin, "N:1|B:\xfe" + repeatedNameMark + "1", "N:+1|B:\xfe"},
	}

	table := &Table{KeySchema: []KeySchemaElement{
		{AttributeName: testKeyHash, KeyType: keyTypeHash},
		{AttributeName: testKeyRange, KeyType: keyTypeRange},
	}}
	s := &MemoryStorage{}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := func(marker string) Item {
				return Item{testKeyHash: tt.hash, testKeyRange: tt.sort, testKeyMarker: str(marker)}
			}

			got, _ := s.rekeyItems(table, itemMap{tt.spelling: item("other"), tt.canonical: item("canonical")})
			if len(got) != 1 {
				t.Fatalf("kept %d items, want 1", len(got))
			}

			for _, kept := range got {
				if *kept[testKeyMarker].S != "canonical" {
					t.Errorf("kept the item saved as %q, want the one saved as %q", tt.spelling, tt.canonical)
				}
			}
		})
	}
}

// A snapshot of an earlier version can hold one name for very many binary keys.
func TestItemMapUnmarshal_ManyRepeatedNames(t *testing.T) {
	t.Parallel()

	const count = 20000

	name := "B:\ufffd"
	data := []byte{'{'}

	for i := range count {
		if i > 0 {
			data = append(data, ',')
		}

		data = fmt.Appendf(data, `%q:{%q:{"N":"%d"}}`, name, testKeyHash, i)
	}

	var items itemMap
	if err := json.Unmarshal(append(data, '}'), &items); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	if len(items) != count {
		t.Fatalf("read %d items, want %d", len(items), count)
	}

	// A name that grows with every repeat makes reading them take cubic time.
	longest := len(name) + len(repeatedNameMark) + len("20000")
	for stored := range items {
		if len(stored) > longest {
			t.Fatalf("an item is held under %d bytes, want at most %d", len(stored), longest)
		}
	}
}

func TestValidateImportedItem_InvalidUTF8Key(t *testing.T) {
	t.Parallel()

	table := &Table{
		KeySchema:            []KeySchemaElement{{AttributeName: testKeyHash, KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: testKeyHash, AttributeType: "S"}},
	}

	if err := validateImportedItem(table, Item{testKeyHash: {S: new("a\xfe")}}); err == nil {
		t.Error("validateImportedItem() error = nil, want an error")
	}
}
