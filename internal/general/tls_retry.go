package general

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// Require exactly one complete ClientHello in a single ordinary TLS record.
// Never retry a partial/multi-message record or any post-handshake data.
func singleClientHello(b []byte) bool {
	if len(b)<9 || b[0]!=22 || b[1]!=3 || b[5]!=1 {return false}
	n:=int(b[3])<<8|int(b[4])
	h:=int(b[6])<<16|int(b[7])<<8|int(b[8])
	return n==len(b)-5 && h==n-4
}

// retryHello owns at most one new upstream socket. Stop once ANY server byte
// is received (even a TLS alert); never replay after the peer has responded.
func (p *Proxy) retryHello(r *running, remote net.Conn, dial dialFunc, addr, original, host string, record []byte, token uint64, allowAlternate bool) (net.Conn, []byte,error) {
	failed := false
	defer func(){p.routes.finishProbe(host,token,failed,time.Now())}()
	choice := p.routes.pick(host)
	attempt := func(c net.Conn, technique string, timeout time.Duration) ([]byte,error,time.Duration) {
		began:=time.Now()
		_ = c.SetDeadline(began.Add(timeout))
		defer c.SetDeadline(time.Time{})
		n,modified,err:=firstTLS(bufio.NewReaderSize(bytes.NewReader(record),len(record)),c,technique)
		p.up.Add(int64(n))
		if modified {p.modified.Add(1)}
		if err!=nil { return nil,err,time.Since(began) }
		var first [1]byte
		n,err=io.ReadFull(c,first[:])
		return first[:n],err,time.Since(began)
	}
	initialWait,retryWait:=5*time.Second,7*time.Second
 // Leave enough of the client's handshake budget for the replacement.
 // Never apply these deadlines to data transfer after the first reply.
 if allowAlternate && dualStackService(host) {
  initialWait,retryWait=2500*time.Millisecond,4*time.Second
 }
 prefix,err,latency:=attempt(remote,choice,initialWait)
	if len(prefix)>0 {
		failed=prefix[0]!=22 && prefix[0]!=23
		p.routes.report(host,choice,prefix[0]==22||prefix[0]==23,time.Now())
		p.routes.measured(choice,latency)
        if failed {r.httpsAlternative.invalidate(host,original,addr)} else {r.httpsAlternative.confirm(host,original,addr,time.Now())}
		return remote,prefix,nil
	}
	if r.ctx.Err()!=nil {return remote,nil,r.ctx.Err()}
	failed = true
	p.routes.report(host,choice,false,time.Now())
	if err==nil {err=io.ErrUnexpectedEOF}
	oldErr:=err
 firstElapsed:=latency.Round(time.Millisecond)
 firstAddr:=addr
 retryStart:=time.Now()
    r.httpsAlternative.invalidate(host,original,addr)
	remote.Close()
	r.remove(remote)
	// Prefer a different public address of this exact TLS name when the
 // initial handshake produced no bytes. If unavailable, keep the original
 // address and existing fallback technique.
 var replacement net.Conn
 var target string
 if allowAlternate {
  if spare:=r.httpsAlternative.takeSpare(host,original,addr,time.Now());spare!="" {
   ctx,cancel:=context.WithTimeout(r.ctx,2*time.Second)
   replacement,err=r.httpsAlternative.fallbackDial(dial)(ctx,"tcp",spare)
   cancel()
   if err!=nil {
    if replacement!=nil {replacement.Close()}
    replacement=nil
    if r.ctx.Err()==nil {r.httpsAlternative.invalidate(host,original,spare)}
   }
   target=spare
  }
  if replacement==nil {replacement,target=r.httpsAlternative.connect(r.ctx,dial,host,original)}
 }
 if replacement!=nil {p.httpsRecovered.Add(1);addr=target}
 if replacement==nil {
  addr=original
  ctx,cancel:=context.WithTimeout(r.ctx,4*time.Second)
  replacement,err=dial(ctx,"tcp",addr)
  cancel()
 }else{err=nil}
 if err!=nil {return remote,nil,fmt.Errorf("initial TLS (%s, %s, %v): %v; retry TCP (%v): %w",choice,firstAddr,firstElapsed,oldErr,time.Since(retryStart).Round(time.Millisecond),err)}
	if !r.add(replacement) {replacement.Close();return remote,nil,context.Canceled}
	remote=replacement
	p.tlsRetries.Add(1)
	next:=p.routes.pick(host)
 if next==choice {next=nextTechnique(choice)}
	setup:=time.Since(retryStart).Round(time.Millisecond)
 prefix,err,latency=attempt(remote,next,retryWait)
	if len(prefix)>0 {
		if prefix[0]==22||prefix[0]==23 {
			p.routes.confirmedFallback(host,choice,next,latency)
			p.tlsRecovered.Add(1)
            p.journal.Add("VPN TLS first byte",fmt.Sprintf("%s %s %s (%v) → %s %s (DNS+TCP %v, TLS %v)",host,firstAddr,choice,firstElapsed,addr,next,setup,latency.Round(time.Millisecond)))
            r.httpsAlternative.confirm(host,original,addr,time.Now())
			failed=false
		} else {r.httpsAlternative.invalidate(host,original,addr)}
		return remote,prefix,nil
	}
	if err==nil {err=io.ErrUnexpectedEOF}
    r.httpsAlternative.invalidate(host,original,addr)
	p.routes.report(host,next,false,time.Now())
    p.routes.failedPair(host,choice,next,time.Now())
	return remote,nil,fmt.Errorf("initial TLS (%s, %s, %v): %v; retry TLS (%s, %s, DNS+TCP %v, TLS %v): %w",choice,firstAddr,firstElapsed,oldErr,next,addr,setup,latency.Round(time.Millisecond),err)
}
