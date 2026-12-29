package errorjournal
import ("fmt";"strings";"testing")
func TestBoundedJournal(t *testing.T){
 var j Journal
 for i:=0;i<Capacity+2;i++ {j.Add("VPN",fmt.Sprintf("error-%05d",i))}
 s:=j.Text()
 if !strings.Contains(s,"Earlier entries omitted: 2")||strings.Contains(s,"error-00000")||!strings.Contains(s,"error-04097"){t.Fatal("incorrect ring retention")}
 if strings.Count(s,"[VPN]")!=Capacity{t.Fatal("incorrect number of entries")}
}
