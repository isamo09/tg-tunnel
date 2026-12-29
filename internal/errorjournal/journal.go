// Package errorjournal retains bounded local diagnostics without logging payloads.
package errorjournal

import (
 "fmt"
 "strings"
 "sync"
 "time"
)
const Capacity = 4096
type Journal struct {
 mu sync.Mutex
 entries [Capacity]string
 next, count int
 dropped uint64
}
func (j *Journal) Add(source, message string) {
 if message=="" {return}
 if len(message)>2048 {message=message[:2048]+"…"}
 message=strings.ReplaceAll(strings.ReplaceAll(message,"\r"," "), "\n"," ")
 line:=fmt.Sprintf("%s [%s] %s",time.Now().Format(time.RFC3339Nano),source,message)
 j.mu.Lock();defer j.mu.Unlock()
 j.entries[j.next]=line
 j.next=(j.next+1)%Capacity
 if j.count<Capacity {j.count++} else {j.dropped++}
}
func (j *Journal) Text() string {
 j.mu.Lock(); defer j.mu.Unlock()
 var out strings.Builder
 if j.dropped>0 {fmt.Fprintf(&out,"Earlier entries omitted: %d\n",j.dropped)}
 for i:=0;i<j.count;i++ {out.WriteString(j.entries[(j.next-j.count+i+Capacity)%Capacity]);out.WriteByte('\n')}
 return out.String()
}
