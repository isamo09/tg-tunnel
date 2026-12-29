package version

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
 "path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDownloadIntegrity(t *testing.T) {
	data := []byte("test payload")
	var requests atomic.Int64
 var good atomic.Bool
	good.Store(true)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/SHA256SUMS.txt" {
			fmt.Fprintf(w, "%x  app\n", sha256.Sum256(data))
			return
		}
		requests.Add(1)
 if good.Load() {
			w.Write(data)
		} else {
			w.Write([]byte("corrupt"))
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	p, e := download(context.Background(), s.Client(), s.URL+"/", "app", dir)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil || string(b) != string(data) {
		t.Fatal(e)
	}
	os.Remove(p)
	good.Store(false)
 // Cancel/consume stage: the verified asset remains available.
 p,e=download(context.Background(),s.Client(),s.URL+"/","app",dir)
 if e!=nil||requests.Load()!=1{t.Fatalf("cache was not reused: %v, requests=%d",e,requests.Load())}
 os.Remove(p)
 // A tampered cache is never accepted; invalid network response also fails.
 cached:=filepath.Join(dir,".lannet-update-cache",fmt.Sprintf("%x.asset",sha256.Sum256(data)))
 if e=os.WriteFile(cached,[]byte("tampered"),0600);e!=nil{t.Fatal(e)}
 if _, e = download(context.Background(), s.Client(), s.URL+"/", "app", dir); e == nil {
		t.Fatal("corruption accepted")
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || files[0].Name()!=".lannet-update-cache" {
		t.Fatal("staged file leaked")
	}
}

func TestProgressWriter(t *testing.T) {
	var b bytes.Buffer
	var n, total int64
	w := progressWriter{w: &b, total: 5, callback: func(a, c int64) { n, total = a, c }}
	if _, e := w.Write([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	if n != 5 || total != 5 || b.String() != "hello" {
		t.Fatal(n, total, b.String())
	}
	if got := ProgressText(5, 5); !strings.Contains(got, "100%") {
		t.Fatal(got)
	}
}
