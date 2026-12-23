package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// The premise of TxTimeout: a transaction whose owner never finishes is rolled back when its
// context expires, releasing the write lock for everyone else.
func TestAbandonedTxReleasesWriteLock(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "t.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE stuck (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	// The owner "hangs": no Commit, no Rollback. Writers succeed once the context has expired.
	time.Sleep(300 * time.Millisecond)
	if err := st.WriteProbe(context.Background()); err != nil {
		t.Fatalf("write lock still held after the tx context expired: %v", err)
	}
	if _, err := st.DB.Exec(`CREATE TABLE after_stuck (x INTEGER)`); err != nil {
		t.Fatalf("write after abandoned tx: %v", err)
	}
}
