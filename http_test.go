package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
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

func request(t *testing.T, client *http.Client, endpoint, query string) string {
	t.Helper()
	resp, err := client.Get(endpoint + "?q=" + url.QueryEscape(query))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %q", resp.StatusCode, body)
	}
	return string(body)
}


func assertIDs(t *testing.T, body string, first, count int) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) != count {
		t.Fatalf("rows = %d, want %d", len(lines), count)
	}
	seen := make(map[int]bool, len(lines))
	for _, line := range lines {
		id, err := strconv.Atoi(line)
		if err != nil || id < first || id >= first+count || seen[id] {
			t.Fatalf("unexpected or duplicate row id %q", line)
		}
		seen[id] = true
	}
	for id := first; id < first+count; id++ {
		if !seen[id] {
			t.Fatalf("missing row id %d", id)
		}
	}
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
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				errs <- err
				return
			}
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status = %d", resp.StatusCode)
				return
			}
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			if len(lines) != 512 {
				errs <- fmt.Errorf("rows = %d, want 512", len(lines))
				return
			}
			seen := make(map[int]bool, len(lines))
			for _, line := range lines {
				id, err := strconv.Atoi(line)
				if err != nil || id < 0 || id >= 512 || seen[id] {
					errs <- fmt.Errorf("unexpected or duplicate row id %q", line)
					return
				}
				seen[id] = true
			}
			for id := 0; id < 512; id++ {
				if !seen[id] {
					errs <- fmt.Errorf("missing row id %d", id)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	body := request(t, client, ts.URL+"/query", "SELECT id FROM table WHERE id > 1999 LIMIT 8")
	assertIDs(t, body, 2000, inserts)
}

func insertQuery(id int) string {
	return fmt.Sprintf(
		"INSERT INTO table (id, sex, age, username, email, phone) VALUES (%d, m, %d, user%d, email%d, phone%d)",
		id, id%120, id, id, id,
	)
}

func TestConcurrentInserts(t *testing.T) {
	table, cleanup := testTable(t)
	defer cleanup()

	ts := httptest.NewServer(newHandler(table))
	defer ts.Close()
	client := ts.Client()

	const inserts = 8
	var wg sync.WaitGroup
	errs := make(chan error, inserts)
	for id := 1000; id < 1000+inserts; id++ {
		id := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := request(t, client, ts.URL+"/exec", insertQuery(id))
			if body != "1" {
				errs <- fmt.Errorf("insert %d response = %q", id, body)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	body := request(t, client, ts.URL+"/query", "SELECT id FROM table WHERE id > 999 LIMIT 8")
	assertIDs(t, body, 1000, inserts)
}

func TestConcurrentInsertAndSelect(t *testing.T) {
	table, cleanup := testTable(t)
	defer cleanup()

	ts := httptest.NewServer(newHandler(table))
	defer ts.Close()
	client := ts.Client()

	const inserts = 8
	var wg sync.WaitGroup
	errs := make(chan error, inserts)
	for id := 2000; id < 2000+inserts; id++ {
		id := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			if body := request(t, client, ts.URL+"/exec", insertQuery(id)); body != "1" {
				errs <- fmt.Errorf("insert %d response = %q", id, body)
			}
		}()
	}
	for i := 0; i < inserts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = request(t, client, ts.URL+"/query", "SELECT id FROM table WHERE id > 0 LIMIT 512")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
