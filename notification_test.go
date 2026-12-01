package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func item(text string) notification {
	n, err := parseNotification(text)
	if err != nil {
		panic(err)
	}
	return n
}

func finishFlash(t *testing.T, c *controls, now time.Time) time.Time {
	t.Helper()
	for phase := 1; phase <= notificationFlashPhases; phase++ {
		if c.flashPhase != phase || !c.noticeDeadline.IsZero() {
			t.Fatalf("unexpected flash or notice timing at phase %d", phase)
		}
		b, _ := overlayFrame(c)
		want := byte(0)
		if phase%2 == 1 {
			want = 0xff
		}
		for _, v := range b {
			if v != want {
				t.Fatalf("incorrect flash frame at phase %d", phase)
			}
		}
		c.noticePresented(now)
		if c.scan(now.Add(notificationFlashStep-time.Nanosecond), 0) {
			t.Fatal("flash changed early")
		}
		now = now.Add(notificationFlashStep)
		if !c.scan(now, 0) {
			t.Fatal("did not redraw after flash phase")
		}
	}
	if c.flashPhase != 0 || !c.noticeDeadline.IsZero() {
		t.Fatal("alert countdown started before text was presented")
	}
	return now
}

func TestNotificationQueueAndSleep(t *testing.T) {
	now := sampleTime
	inbox := make(chan notification, 3)
	c := controls{page: 2, timeout: time.Minute, lastActivity: now.Add(-time.Minute), asleep: true, inbox: inbox}
	inbox <- item("first")
	c.scan(now, 0)
	if c.asleep || c.notice == nil || c.notice.lines[0] != "FIRST" {
		t.Fatal("did not wake to first notification")
	}
	inbox <- item("second")
	now = finishFlash(t, &c, now)
	c.scan(now.Add(20*time.Second), 0)
	if c.notice.lines[0] != "FIRST" {
		t.Fatal("unpresented notice timed out")
	}
	now = now.Add(20 * time.Second)
	c.noticePresented(now)
	c.scan(now.Add(30*time.Second-time.Nanosecond), 0)
	if c.notice.lines[0] != "FIRST" {
		t.Fatal("first notice did not get full duration")
	}
	now = now.Add(30 * time.Second)
	c.scan(now, 0)
	if c.asleep || c.notice.lines[0] != "SECOND" || c.flashPhase != 0 {
		t.Fatal("queue did not display second notice directly")
	}
	c.noticePresented(now)
	c.scan(now.Add(30*time.Second-time.Nanosecond), 0)
	if c.notice == nil {
		t.Fatal("second notice did not get full duration")
	}
	now = now.Add(30*time.Second)
	c.scan(now, 0)
	if !c.asleep || c.page != 2 || c.notice != nil {
		t.Fatal("did not restore previous sleep/page")
	}
	inbox <- item("third")
	now = now.Add(time.Second)
	c.scan(now, 0)
	finishFlash(t, &c, now)
}

func TestNotificationDismissPreservesPageAndConsumesKey(t *testing.T) {
	for i := range keys {
		now := sampleTime
		inbox := make(chan notification, 2)
		c := controls{page: 3, timeout: time.Minute, lastActivity: now.Add(-50 * time.Second), inbox: inbox}
		inbox <- item("one")
		inbox <- item("two")
		c.scan(now, 0)
		now = finishFlash(t, &c, now)
		c.noticePresented(now)
		mask := byte(1 << i)
		c.scan(now, mask)
		now = now.Add(40 * time.Millisecond)
		c.scan(now, mask)
		if c.notice == nil || c.notice.lines[0] != "TWO" {
			t.Fatalf("key %s did not dismiss first", keys[i])
		}
		c.noticePresented(now)
		c.scan(now.Add(time.Second), mask)
		if c.notice == nil || c.notice.lines[0] != "TWO" {
			t.Fatal("held key dismissed second notice")
		}
		now = now.Add(30 * time.Second)
		c.scan(now, mask)
		if c.asleep || c.page != 3 || c.notice != nil {
			t.Fatal("awake page not restored")
		}
		c.scan(now.Add(9*time.Second), mask)
		if c.asleep {
			t.Fatal("idle timer was not paused")
		}
		c.scan(now.Add(10*time.Second), mask)
		if !c.asleep {
			t.Fatal("remaining idle time was not restored")
		}
	}
}

func TestDurationSliderAndPersistence(t *testing.T) {
	now := sampleTime
	c := controls{page: 3, timeout: time.Minute, lastActivity: now}
	press := func(mask byte) {
		for _, m := range []byte{mask, mask, 0, 0} {
			c.scan(now, m)
			now = now.Add(50 * time.Millisecond)
		}
	}
	press(settingsChord)
	if !c.settings || c.durationSeconds() != 30 {
		t.Fatal("slider did not open at default")
	}
	a, _ := overlayFrame(&c)
	press(1 << 2)
	b, _ := overlayFrame(&c)
	if a == b || c.durationSeconds() != 29 {
		t.Fatal("slider did not update")
	}
	dir := t.TempDir()
	if err := saveNotificationDuration(dir, c.durationSeconds()); err != nil {
		t.Fatal(err)
	}
	if got := loadNotificationDuration(dir); got != 29 {
		t.Fatalf("reloaded duration %d", got)
	}
	press(1 << 4)
	if c.settings || c.page != 3 {
		t.Fatal("settings did not return to the prior page")
	}
}

func TestNotificationSocketAcceptanceAndBackpressure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	inbox, closeServer, err := listenNotifications(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeServer()
	if _, cleanup, err := listenNotifications(dir); err == nil {
		cleanup()
		t.Fatal("second listener replaced active endpoint")
	}
	path := filepath.Join(dir, socketName)
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("endpoint has wrong permissions: %v %v", st, err)
	}
	send := func(raw string) string {
		t.Helper()
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		if _, err := fmt.Fprintln(conn, raw); err != nil {
			t.Fatal(err)
		}
		reply, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(reply)
	}
	if got := send("A\x1b[2J"); !strings.HasPrefix(got, "ERR ") {
		t.Fatal("control bytes accepted:", got)
	}
	for i := 0; i < queueSize; i++ {
		if got := send(fmt.Sprintf("Message %d", i)); got != "OK" {
			t.Fatal("queue rejected item before it was full:", got)
		}
	}
	if got := send("Overflow"); got != "ERR queue full" {
		t.Fatal("queue silently accepted overflow:", got)
	}
	for i := 0; i < queueSize; i++ {
		if got, want := strings.Join((<-inbox).lines, " "), fmt.Sprintf("MESSAGE %d", i); got != want {
			t.Fatalf("out of order: %q != %q", got, want)
		}
	}
}

func TestNotificationWrapping(t *testing.T) {
	for _, text := range []string{"", "   ", "outside: é", strings.Repeat("a", 85), strings.Repeat("A2345678 ", 9)} {
		if _, err := parseNotification(text); err == nil {
			t.Fatalf("accepted unsupported or oversized %q", text)
		}
	}
	msg := item(strings.Repeat("x", 84))
	if len(msg.lines) != 4 || msg.lines[3] != strings.Repeat("X", 21) {
		t.Fatal("incorrect long-word wrapping:", msg)
	}
	for r := rune('!'); r <= '~'; r++ {
		if _, ok := glyph[[]rune(strings.ToUpper(string(r)))[0]]; !ok {
			t.Errorf("accepted character %q is not drawable", r)
		}
	}
}

func TestNotificationLayoutAndCountdown(t *testing.T) {
	for _, tc := range []struct {
		text   string
		height int
	}{
		{"Ping", 21}, {"ONE TWO THREE FOUR FIVE SIX", 14}, {strings.Repeat("X", 84), 7},
	} {
		msg := item(tc.text)
		if msg.face.height != tc.height {
			t.Fatalf("glyph height for %q = %d, want %d", tc.text, msg.face.height, tc.height)
		}
		c := controls{notice: &msg}
		frame, _ := overlayFrame(&c)
		_, bar := countdownPage(countdownPixels, 0)
		if [128]byte(frame[896:]) != bar {
			t.Fatal("bottom page contains anything other than countdown")
		}
		if tc.height == 21 && [128]byte(frame[:128]) != ([128]byte{}) {
			t.Fatal("short notification has an unexpected heading")
		}
	}
	c := controls{}
	msg := item("Timer")
	c.notice = &msg
	c.noticePresented(sampleTime)
	for i, want := range []int{124, 62, 0} {
		if got := c.countdownWidth(sampleTime.Add(time.Duration(i) * 15 * time.Second)); got != want {
			t.Errorf("countdown at step %d = %d, want %d", i, got, want)
		}
	}
	for n := 0; n <= countdownPixels; n++ {
		page, data := countdownPage(n, 0)
		var b [1024]byte
		copy(b[128*page:], data[:])
		rotated := rotate180(b)
		gotPage, gotData := countdownPage(n, 180)
		if gotPage != 0 || gotData != [128]byte(rotated[:128]) {
			t.Fatalf("partial countdown doesn't match rotated full frame at width %d", n)
		}
	}
}

func TestNotificationFooterLayout(t *testing.T) {
	for _, raw := range []string{"body\t", "body\t ", "\tfooter", "body\tfooter\tagain", "body\tinval\x1bid", "body\t" + strings.Repeat("x", 22)} {
		if _, err := parseNotification(raw); err == nil {
			t.Errorf("accepted invalid layout %q", raw)
		}
	}
	for _, raw := range []string{"3 commits pushed\tpi4-dashboard/main", "Keep the screen awake for queued alerts\tpi4-dashboard/main", "ONE TWO THREE FOUR FIVE SIX\ta", strings.Repeat("x", 84) + "\t" + strings.Repeat("x", 21)} {
		msg := item(raw)
		if msg.footer == "" {
			t.Fatal("missing footer")
		}
		c := controls{notice: &msg}
		b, desc := overlayFrame(&c)
		if !strings.HasSuffix(desc, " | "+msg.footer) {
			t.Fatal(desc)
		}
		bodyOnly := msg
		bodyOnly.footer = ""
		plain, _ := overlayFrame(&controls{notice: &bodyOnly})
		if b == plain {
			t.Fatal("footer did not change frame")
		}
		var want [1024]byte
		drawNoticeText(&want, 2, footerY, footerFace, msg.footer)
		for x := range 128 {
			if b[768+x]&0xf8 != want[768+x] {
				t.Fatalf("footer clipped or mixed with body at column %d", x)
			}
		}
		_, bar := countdownPage(countdownPixels, 0)
		if [128]byte(b[896:]) != bar {
			t.Fatal("footer overlaps countdown page")
		}
	}
	if msg := item("3 commits pushed\tpi4-dashboard/main"); msg.face.height < 14 {
		t.Fatal("GitHub example should have a large headline", msg)
	}
}

func TestLongNotificationUsesIntermediateGlyphs(t *testing.T) {
	msg := item("Keep the screen awake for queued alerts\tpi4-dashboard/main")
	if msg.face.height != 10 || len(msg.lines) != 4 || footerFace.height != 5 {
		t.Fatalf("long headline should use four 10-pixel lines with a 5-pixel footer: %+v", msg)
	}
	if got := strings.Join(msg.lines, " "); got != "KEEP THE SCREEN AWAKE FOR QUEUED ALERTS" {
		t.Fatal("long headline did not preserve whole words:", got)
	}
	b, _ := overlayFrame(&controls{notice: &msg})
	y := (bodyWithFooter - msg.face.blockHeight(len(msg.lines))) / 2
	for range msg.lines[:len(msg.lines)-1] {
		y += msg.face.height
		for row := y; row < y+3; row++ {
			for x := range 128 {
				if b[row/8*128+x]&(1<<(row%8)) != 0 {
					t.Fatalf("expected three blank pixel rows between lines; row %d not blank", row)
				}
			}
		}
		y += 3
	}
	if y+msg.face.height >= footerY {
		t.Fatal("headline should leave a blank row above the footer")
	}
}

func TestNotificationAlignment(t *testing.T) {
	for _, raw := range []string{"Keep the screen awake for queued alerts\tpi4-dashboard/main", "Ping\tpi4"} {
		msg := item(raw)
		b, _ := overlayFrame(&controls{notice: &msg})
		firstInk := func(y, height int) int {
			for x := range 128 {
				for row := y; row < y+height; row++ {
					if b[row/8*128+x]&(1<<(row%8)) != 0 {
						return x
					}
				}
			}
			return -1
		}
		check := func(y int, face noticeFace, line string) {
			t.Helper()
			want := 2
			if len(msg.lines) == 1 {
				want = (128 - face.textWidth(len(line))) / 2
			}
			if got := firstInk(y, face.height); got != want {
				t.Errorf("%q starts at %d, want %d", line, got, want)
			}
		}
		y := (bodyWithFooter - msg.face.blockHeight(len(msg.lines))) / 2
		for _, line := range msg.lines {
			check(y, msg.face, line)
			y += msg.face.height + msg.face.lineGap
		}
		check(footerY, footerFace, msg.footer)
	}
}

func TestNotificationWithoutFlash(t *testing.T) {
	inbox := make(chan notification, 1)
	inbox <- item("direct")
	c := controls{inbox: inbox, timeout: time.Minute, lastActivity: sampleTime, flashDisabled: true}
	if !c.scan(sampleTime, 0) || c.flashPhase != 0 || c.notice == nil {
		t.Fatal("with flashing disabled, the notification should appear directly")
	}
	c.noticePresented(sampleTime)
	if got := c.noticeDeadline.Sub(sampleTime); got != 30*time.Second {
		t.Fatalf("notification duration = %s, want 30s", got)
	}
}
