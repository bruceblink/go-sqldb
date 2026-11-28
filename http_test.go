package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/bruceblink/go-sqldb/db"
	"github.com/bruceblink/go-sqldb/node"
	"github.com/bruceblink/go-sqldb/page"
)

func testTable(t *testing.T) (*page.Table, func()) {
	t.Helper()
	file := t.TempDir() + "/http.db"
	table, err := db.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	for i := uint32(0); i < 512; i++ {
		row := &node.Row{Id: i, Sex: 'm', Age: uint8(i % 120)}
		copy(row.Username[:], "user-"+strconv.FormatUint(uint64(i), 10))
		if err := table.Insert(row); err != nil {
			db.Close(table)
			t.Fatal(err)
		}
	}
	return table, func() { _ = db.Close(table); _ = os.Remove(file) }
}

func TestConcurrentQueries(t *testing.T) {
	table, cleanup := testTable(t)
	defer cleanup()

	ts := httptest.NewServer(newHandler(table))
	defer ts.Close()

	const requests = 16
	var wg sync.WaitGroup
	errs := make(chan error, requests)
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(ts.URL + "/query?q=SELECT%20id%20FROM%20table%20LIMIT%20512")
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status = %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
