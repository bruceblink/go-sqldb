package main

import (
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/bruceblink/go-sqldb/db"
	"github.com/bruceblink/go-sqldb/node"
	"github.com/bruceblink/go-sqldb/page"
	"github.com/bruceblink/go-sqldb/parser"
	"github.com/bruceblink/go-sqldb/planner"
	"github.com/bruceblink/go-sqldb/utils"
)

// newHandler builds the HTTP surface around one database table. Keeping request
// state inside each handler invocation is important because net/http serves
// requests concurrently.
func newHandler(t *page.Table) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/query", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		query := request.URL.Query().Get("q")
		if query == "" {
			_, _ = fmt.Fprint(writer, "need /query?q=SELECT")
			return
		}

		p := &parser.Parser{}
		if p.GetSQLType(query) != parser.SELECT {
			_, _ = fmt.Fprint(writer, "not a SELECT statement")
			return
		}
		ast, err := p.ParseSelect(query)
		if err != nil {
			_, _ = fmt.Fprintf(writer, "parse %s, error: %v", query, err)
			return
		}

		plan := planner.NewPlan(t)
		resultPipe, err := plan.SelectPrepare(ast)
		if err != nil {
			_, _ = fmt.Fprint(writer, err)
			return
		}
		for row := range resultPipe {
			if len(ast.Projects) == 1 && ast.Projects[0] == parser.ASTERISK {
				node.WriteRow(writer, row)
				continue
			}
			outRow := make([]string, 0, 3)
			for _, proj := range ast.Projects {
				switch strings.ToUpper(proj) {
				case "ID":
					outRow = append(outRow, fmt.Sprintf("%d", row.Id))
				case "SEX":
					outRow = append(outRow, fmt.Sprintf("%c", row.Sex))
				case "AGE":
					outRow = append(outRow, fmt.Sprintf("%d", row.Age))
				case "USERNAME":
					outRow = append(outRow, string(row.Username[:utils.Length(row.Username[:])]))
				case "EMAIL":
					outRow = append(outRow, string(row.Email[:utils.Length(row.Email[:])]))
				case "PHONE":
					outRow = append(outRow, string(row.Phone[:utils.Length(row.Phone[:])]))
				}
			}
			_, _ = fmt.Fprint(writer, strings.Join(outRow, "\t"), "\n")
		}
	})

	mux.HandleFunc("/exec", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		query := request.URL.Query().Get("q")
		if query == "" {
			_, _ = fmt.Fprint(writer, "need /exec?q=INSERT")
			return
		}

		p := &parser.Parser{}
		if p.GetSQLType(query) != parser.INSERT {
			_, _ = fmt.Fprint(writer, "not a INSERT statement")
			return
		}
		ast, err := p.ParseInsert(query)
		if err != nil {
			_, _ = fmt.Fprint(writer, err)
			return
		}
		plan := planner.NewPlan(t)
		cnt, err := plan.Insert(ast)
		if err != nil {
			_, _ = fmt.Fprint(writer, err)
			return
		}
		_, _ = fmt.Fprint(writer, cnt)
	})
	return mux
}

func main() {
	if len(os.Args) < 2 {
		panic("Database file name must provide")
	}

	fileName := os.Args[1]
	t, err := db.Open(fileName)
	if err != nil {
		panic(err)
	}
	defer db.Close(t)

	go http.ListenAndServe(":8080", newHandler(t))

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs
}
