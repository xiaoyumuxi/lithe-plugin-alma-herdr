package transcript

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"alma-herdr/core"
)

func ocExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func newOpenCodeFixture(t *testing.T, home, cwd string) (string, *sql.DB) {
	t.Helper()
	path := openCodePath(DiscoverOptions{HomeDir: home})
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ocExec(t, db, `PRAGMA journal_mode=WAL;
 CREATE TABLE session_v2(id,directory,title,time_created,time_updated,parent_id,time_archived,time_busy,time_idle);
 CREATE TABLE session_message(id,session_id,type,seq,data);
 CREATE TABLE session_part(message_id,session_id,ordinal,type,call_id,data);`)
	ocExec(t, db, "INSERT INTO session_v2 VALUES('ses_demo',?,'Demo',1000,9000,NULL,NULL,3000,4000)", cwd)
	return path, db
}

func TestOpenCodeHistory(t *testing.T) {
	home := t.TempDir()
	path, db := newOpenCodeFixture(t, home, "/app")
	ocExec(t, db, `INSERT INTO session_v2 VALUES
 ('ses_child','/app','Child',0,8000,'ses_demo',NULL,NULL,NULL),
 ('ses_old','/app','Archived',1,5000,NULL,6000,NULL,NULL);
 INSERT INTO session_message VALUES
 ('u','ses_demo','user',0,'{"text":"test","time":{"created":1000}}'),
 ('a','ses_demo','assistant',1,'{"model":{"id":"demo"},"time":{"created":1200,"firstToken":1350,"completed":2000},"tokens":{"input":100,"output":20,"cache":{"read":50,"write":15}}}'),
 ('b','ses_demo','assistant',2,'{"time":{"created":2100,"completed":4000},"tokens":{"input":200,"output":10,"cache":{"read":80,"write":0}}}'),
 ('u2','ses_demo','user',3,'{"text":"again","time":{"created":6000}}'),
 ('c','ses_demo','assistant',4,'{"time":{"created":6100},"tokens":{"input":8,"output":1}}');
 INSERT INTO session_part VALUES
 ('a','ses_demo',0,'reasoning',NULL,'{"text":"review"}'),
 ('a','ses_demo',1,'tool','tool_1','{"name":"read","state":{"status":"completed","input":{"filePath":"main.go"},"content":[{"type":"text","text":"package main"}]}}'),
 ('b','ses_demo',0,'text',NULL,'{"text":"done"}'),
 ('c','ses_demo',0,'text',NULL,'{"text":"ok"}');`)
	opts := DiscoverOptions{HomeDir: home, Cwd: "/app", Since: time.UnixMilli(5000)}
	reg := DefaultRegistry()
	sessions, err := reg.Discover(core.AgentOpenCode, opts)
	if err != nil || len(sessions) != 1 || sessions[0].Path != filepath.Join(path, "ses_demo") {
		t.Fatalf("discovery: %+v %v", sessions, err)
	}
	key := sessions[0].Path
	if OpenCodeBusy(key) {
		t.Fatal("idle session marked busy")
	}
	r, err := reg.Open(core.AgentOpenCode, key)
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.ReadInitial(2)
	if err != nil || !p.HasMore || len(p.Items) != 2 || !p.Items[1].Streaming || p.Items[1].Usage.Input != 8 {
		t.Fatalf("initial: %+v %v", p, err)
	}
	older, err := r.LoadOlder(10)
	if err != nil || older.HasMore || len(older.Items) != 4 {
		t.Fatalf("older: %+v %v", older, err)
	}
	if older.Items[1].Kind != core.ItemThinking || older.Items[2].Tool.FilePath != "main.go" || older.Items[2].Tool.Result != "package main" {
		t.Fatal(older.Items)
	}
	want := core.TurnUsage{Input: 445, Output: 30, CacheRead: 130, CacheWrite: 15, HasCacheRead: true, HasCacheWrite: true, FirstTokenMS: 150, DurationMS: 3000}
	if got := older.Items[3].Usage; got == nil || *got != want {
		t.Fatalf("usage=%+v", got)
	}
	settings, err := r.Settings()
	if err != nil || settings.Model != "demo" {
		t.Fatal(settings, err)
	}
	ocExec(t, db, `UPDATE session_part SET data='{"text":"updated"}' WHERE message_id='c';
 UPDATE session_message SET data='{"time":{"created":6100,"completed":7500},"tokens":{"input":8,"output":2}}' WHERE id='c';
 UPDATE session_v2 SET time_busy=9000 WHERE id='ses_demo'`)
	if !OpenCodeBusy(key) {
		t.Fatal("missing busy flag")
	}
	p, err = r.Tail()
	if err != nil || !p.Replace || len(p.Items) != 6 {
		t.Fatal(p, err)
	}
	if last := p.Items[5]; last.Streaming || last.Text != "updated" || last.Usage.Output != 2 || last.Usage.DurationMS != 1500 {
		t.Fatal(last)
	}
	if p, err = r.Tail(); err != nil || p.Replace || len(p.Items) != 0 {
		t.Fatal(p, err)
	}
	var turns Turns
	if list, err := turns.Read(r); err != nil || len(list) != 2 || list[1].Body != "updated" {
		t.Fatal(list, err)
	}
}

func TestOpenCodeLegacyAlongsideV2(t *testing.T) {
	home := t.TempDir()
	_, db := newOpenCodeFixture(t, home, "/app")
	ocExec(t, db, `CREATE TABLE session AS SELECT * FROM session_v2;
 INSERT INTO session VALUES('ses_old','/legacy',NULL,1,2,NULL,NULL,NULL,NULL);
 CREATE TABLE message(id,session_id,time_created,data);
 CREATE TABLE part(id,session_id,message_id,data);
 INSERT INTO message VALUES('u','ses_old',1,'{"role":"user"}'),('a','ses_old',2,'{"role":"assistant","modelID":"m","tokens":{"input":20,"output":6}}');
 INSERT INTO part VALUES('p1','ses_old','u','{"type":"text","text":"hello"}'),('p2','ses_old','u','{"type":"text","synthetic":true,"text":"hidden"}'),('p3','ses_old','a','{"type":"text","text":"hi"}');`)
	list, err := (openCodeSource{}).Discover(DiscoverOptions{HomeDir: home})
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	r := NewReader(openCodeSource{}, list[1].Path)
	items, err := r.ReadHead(3)
	if err != nil || len(items) != 2 || items[0].Text != "hello" || items[1].Usage.Output != 6 {
		t.Fatal(items, err)
	}
}
