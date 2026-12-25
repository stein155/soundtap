// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package mdns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/stein155/soundtap/app/internal/sysbus"
)

// browse follows avahi's service browser and reports peers, re-reporting known ones every
// MaxBrowseDelay so a quiet but healthy speaker never goes stale.
func (r *Responder) browse(ctx context.Context) {
	r.mu.Lock()
	self, updates := r.service.ID, r.peers
	r.mu.Unlock()

	tbl := newTable(self)

	tick := time.NewTicker(MaxBrowseDelay)
	defer tick.Stop()

	var last string

	for ctx.Err() == nil {
		err := r.browseSession(ctx, tbl, updates, tick.C)
		if ctx.Err() != nil {
			return
		}

		if errors.Is(err, errRefresh) {
			continue
		}

		if now := errText(err); now != last {
			last = now

			r.note("avahi browser stopped: " + now)
			r.log.Info("avahi browser stopped", "err", err, "retry", r.restartDelay)
		}

		select {
		case <-ctx.Done():
		case <-time.After(r.restartDelay):
		}
	}
}

// instanceKey is one instance on one interface, as avahi reports them.
type instanceKey struct {
	iface int32
	name  string
}

// browseQueue is how many signals may wait on the browser's connection. A new browser
// reports every instance at once, per interface and for IPv4 and IPv6 each, and each
// resolver then answers: a full house of maxPeers is some four signals a peer. More than
// this at once is no household, and ends the session (errSignalsLost).
const browseQueue = 8 * maxPeers

// browseSession browses over one bus connection until browseRefresh has passed (errRefresh),
// ctx ends, signals were lost, or the bus or avahi-daemon goes away. The connection ends
// with it, and avahi then frees the browser and every resolver made over it.
func (r *Responder) browseSession(ctx context.Context, tbl *table, updates chan<- Peer, tick <-chan time.Time) error {
	conn, err := sysbus.DialQueue(ctx, r.bus, callWait, browseQueue)
	if err != nil {
		return fmt.Errorf("mdns: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Before the browser exists: avahi may report the first instances before the call
	// that made the browser has returned its path. The same holds for each resolver.
	err = watchAvahi(ctx, conn, avahiBrowser, avahiResolver)
	if err != nil {
		return err
	}

	brw := &browser{
		r: r, c: conn, t: tbl, updates: updates, path: "", want: map[instanceKey]struct{}{},
		listed: map[instanceKey]struct{}{}, resolvers: map[instanceKey]dbus.ObjectPath{},
		keys: map[dbus.ObjectPath]instanceKey{}, free: nil,
	}

	err = brw.start(ctx)
	if err != nil {
		return err
	}

	refresh := time.NewTimer(r.browseRefresh)
	defer refresh.Stop()

	return brw.follow(ctx, refresh.C, tick)
}

var (
	// errRefresh ends one browser's run so the next one starts.
	errRefresh = errors.New("refresh")
	// errSignalsLost ends a session whose signals came faster than they were read.
	errSignalsLost = errors.New("signals from avahi were lost")
	// errBusClosed ends a session whose bus connection went away.
	errBusClosed = errors.New("bus connection closed")
	// errBrowserFailed is avahi's Failure signal for our browser.
	errBrowserFailed = errors.New("avahi browser failed")
)

// itemMinFields is how much of an ItemNew or ItemRemove body item reads: interface,
// protocol and name.
const itemMinFields = 3

// browser is one session's service browser and the resolver of each instance it reported.
//
// A resolver stays for as long as avahi reports its instance, and says Found again whenever
// one of the instance's records changes. A single resolve at ItemNew is not enough: a
// speaker that restarts into new firmware sends no goodbye for its old TXT record, so
// avahi's cache still holds that record when the instance is reported again, and a resolve
// at that moment answers with the version of before the restart (2026-12-24: three updated
// speakers stayed listed with their old version until the next browser).
type browser struct {
	r       *Responder
	c       *sysbus.Conn
	t       *table
	updates chan<- Peer

	path dbus.ObjectPath
	// want is the instances avahi reports now, listed those of them the table took, and
	// resolvers those that have a resolver. A signal changes these without calling avahi;
	// step then makes or frees one resolver at a time.
	want      map[instanceKey]struct{}
	listed    map[instanceKey]struct{}
	resolvers map[instanceKey]dbus.ObjectPath
	keys      map[dbus.ObjectPath]instanceKey // resolvers, the other way round
	free      []dbus.ObjectPath               // resolvers of instances that went, to free
}

// start makes the browser. A new browser lists the peers there are now; one that left
// while no browser ran never sends its departure. So the table starts over, or the tick
// keeps reporting a vanished peer as online forever.
func (b *browser) start(ctx context.Context) error {
	err := call(ctx, b.c, "/", avahiServer, "ServiceBrowserNew", ifaceAny, protoAny, serviceType, anyDomain, noFlags).
		Store(&b.path)
	if err != nil {
		return fmt.Errorf("mdns: new service browser: %w", err)
	}

	b.t.reset()

	b.r.note("avahi browser started")

	return nil
}

// follow handles the browser's and the resolvers' reports until refresh fires (errRefresh),
// ctx ends (nil), or the bus, avahi or the browser fails.
//
// Signals go before everything else. The connection holds only a few that wait and drops
// the rest, and a peer's records and its departure come as signals now, each said once. So
// no signal waits behind a call to avahi: a resolver is made or freed (step) only when none
// is waiting. If one is dropped all the same, the session ends and the next browser lists
// what there is, after browse's wait, so that a flood of names cannot make this spin.
func (b *browser) follow(ctx context.Context, refresh, tick <-chan time.Time) error {
	for ctx.Err() == nil {
		// Before the signals, or a host that keeps them coming would hold these two off.
		select {
		case <-refresh:
			return errRefresh
		case <-tick:
			b.report()
		default:
		}

		busy, err := b.next(ctx)
		if err != nil {
			return err
		}

		if busy {
			continue
		}

		select {
		case <-ctx.Done():
		case <-b.c.Done():
			return errBusClosed
		case sig := <-b.c.Signals():
			err = b.signal(sig)
			if err != nil {
				return err
			}
		case <-refresh:
			return errRefresh
		case <-tick:
			b.report()
		}
	}

	return nil
}

// report sends every known peer again, see MaxBrowseDelay.
func (b *browser) report() {
	peers := b.t.all()
	for i := range peers {
		send(b.updates, &peers[i])
	}
}

// next handles a signal that waits, or else makes the one call to avahi that is due
// (step). It reports whether it did either.
func (b *browser) next(ctx context.Context) (bool, error) {
	if b.c.Dropped() != 0 {
		return false, errSignalsLost
	}

	select {
	case sig := <-b.c.Signals():
		return true, b.signal(sig)
	default:
		return b.step(ctx)
	}
}

// signal handles one signal without calling avahi: avahi leaving ends the session, a
// resolver's report updates its peer, a report of the browser's adds or departs an instance.
func (b *browser) signal(sig *dbus.Signal) error {
	if avahiLeft(sig) {
		return errAvahiGone
	}

	if key, ok := b.keys[sig.Path]; ok {
		b.answer(key, sig)

		return nil
	}

	if sig.Path != b.path {
		return nil // a resolver freed since
	}

	switch sig.Name {
	case avahiBrowser + ".ItemNew":
		key, ok := item(sig)
		_, known := b.want[key]

		switch {
		case !ok:
			b.r.note("skipped: not an IPv4 instance")
		case !known && len(b.want) >= maxPeers && !b.makeRoom():
			b.r.note("ignored: too many instances resolving: " + key.name)
		default:
			b.want[key] = struct{}{}
		}
	case avahiBrowser + ".ItemRemove":
		if key, ok := item(sig); ok {
			b.forget(key)

			gone := b.t.removed(interfaceName(key.iface), key.name)
			for i := range gone {
				send(b.updates, &gone[i])
			}

			b.r.note(b.t.why + ": " + key.name + " on " + interfaceName(key.iface))
		}
	case avahiBrowser + ".Failure":
		return fmt.Errorf("%w: %s", errBrowserFailed, firstString(sig.Body))
	default:
		// The browser's other signals (AllForNow, CacheExhausted) change nothing here.
	}

	return nil
}

// forget drops an instance avahi no longer reports. Its resolver goes too, also when the
// instance is reported again before step has freed it: the new report gets a new one,
// which answers with the records as they are then.
func (b *browser) forget(key instanceKey) {
	delete(b.want, key)
	delete(b.listed, key)

	if path, ok := b.resolvers[key]; ok {
		delete(b.resolvers, key)
		delete(b.keys, path)

		b.free = append(b.free, path)
	}
}

// makeRoom forgets one instance that is not in the table: one whose records never came, or
// a phone with the app. Names like that, which any host can announce, would otherwise hold
// every place for as long as avahi reports them and keep a real speaker out. Forgotten, it
// is back with the next browser. It reports whether there was one.
func (b *browser) makeRoom() bool {
	for key := range b.want {
		if _, ok := b.listed[key]; !ok {
			b.forget(key)

			return true
		}
	}

	return false
}

// step makes the one call to avahi that is due: it frees the resolver of an instance that
// went, or else makes one for an instance that has none. It reports whether there was one.
// An error is avahi not answering: the session ends, and its resolvers with the connection.
func (b *browser) step(ctx context.Context) (bool, error) {
	if last := len(b.free) - 1; last >= 0 {
		path := b.free[last]
		b.free = b.free[:last]

		err := call(ctx, b.c, path, avahiResolver, "Free").Err
		if err != nil && sysbus.ErrorName(err) == "" {
			return true, fmt.Errorf("mdns: free service resolver: %w", err)
		}

		return true, nil
	}

	for key := range b.want {
		if _, ok := b.resolvers[key]; !ok {
			return true, b.resolve(ctx, key)
		}
	}

	return false, nil
}

// resolve makes the resolver of key. Its answers come as signals, the first maybe before
// this call returns: it waits in the queue meanwhile.
func (b *browser) resolve(ctx context.Context, key instanceKey) error {
	var path dbus.ObjectPath

	err := call(ctx, b.c, "/", avahiServer, "ServiceResolverNew",
		key.iface, protoIPv4, key.name, serviceType, anyDomain, protoIPv4, noFlags).Store(&path)

	switch {
	case err == nil:
		b.resolvers[key] = path
		b.keys[path] = key
	case sysbus.ErrorName(err) != "":
		// avahi refused: the instance waits for the next browser rather than be asked for
		// over and over.
		b.forget(key)
		b.r.note("not resolved: " + key.name + ": " + err.Error())
	default:
		// No answer: avahi may have made a resolver this side does not know the path of.
		return fmt.Errorf("mdns: new service resolver: %w", err)
	}

	return nil
}

// answer handles what the resolver of key says. Failure is avahi finding no complete set of
// records within its wait, at first or after one expired. The resolver keeps asking and
// says Found once they are there, so a speaker whose answer is late (an ST20 off-channel
// for a scan) is listed when it comes. The table keeps what it has meanwhile: whether a
// peer is still there is avahi's ItemRemove and the registry's probe to say.
func (b *browser) answer(key instanceKey, sig *dbus.Signal) {
	switch sig.Name {
	case avahiResolver + ".Found":
		if res, ok := found(sig); ok {
			b.resolved(key, &res)
		}
	case avahiResolver + ".Failure":
		b.r.note("not resolved: " + key.name + ": " + firstString(sig.Body))
	default:
	}
}

// resolved applies an instance's records and reports the peer.
func (b *browser) resolved(key instanceKey, res *resolved) {
	iface := interfaceName(key.iface)

	changed := b.t.resolved(iface, key.name, *res, onLink)
	for i := range changed {
		send(b.updates, &changed[i])
	}

	if strings.HasPrefix(b.t.why, whyPeer) {
		b.listed[key] = struct{}{}
	}

	// Without an id in TXT it is no speaker but a phone with the app, whose host name its
	// owner chose, such as "Telefoon-van-Jan": that name stays out of the support bundle.
	host := res.host + " "
	if b.t.why == whyNoID {
		host = ""
	}

	b.r.note(b.t.why + ": " + key.name + " on " + iface + " (" + host +
		res.ip.String() + ":" + strconv.Itoa(int(res.port)) + ")")
}

// found reads a resolver's Found: interface, protocol, name, type, domain, host, address
// protocol, address, port, TXT, flags.
func found(sig *dbus.Signal) (resolved, bool) {
	var (
		iface, proto, aproto          int32
		name, typ, domain, host, addr string
		port                          uint16
		txt                           [][]byte
		flags                         uint32
	)

	err := dbus.Store(sig.Body, &iface, &proto, &name, &typ, &domain, &host, &aproto, &addr, &port, &txt, &flags)
	if err != nil {
		return resolved{}, false
	}

	return resolved{host: host, ip: net.ParseIP(addr).To4(), port: port, txt: parseTXT(txt)}, true
}

// item reads an ItemNew or ItemRemove of an IPv4 instance: interface, protocol, name,
// type, domain, flags.
func item(sig *dbus.Signal) (instanceKey, bool) {
	var key instanceKey
	if len(sig.Body) < itemMinFields {
		return key, false
	}

	iface, _ := sig.Body[0].(int32)
	proto, _ := sig.Body[1].(int32)
	name, ok := sig.Body[2].(string)
	key.iface, key.name = iface, name

	return key, ok && proto == protoIPv4
}

func firstString(body []any) string {
	if len(body) > 0 {
		str, _ := body[0].(string)

		return str
	}

	return ""
}

func send(updates chan<- Peer, peer *Peer) {
	select {
	case updates <- *peer:
	default: // a slow registry must not stall the browse
	}
}

// table is what avahi has reported: per instance, per interface, because a speaker on two
// interfaces is reported twice and is only gone when both are.
//
// A speaker is its id at its address, not its instance. A renamed speaker announces a new
// instance, and when the goodbye for the old one is lost avahi keeps both until the old one
// expires. Of the instances with one id at one address only the one that appeared last is
// listed (rank), and the end of another says nothing about the speaker. Instances with one
// id at different addresses are each listed, as two speakers would be: which of them holds
// the id is for the device list to say, which checks that the holder still answers.
type table struct {
	self  string
	known map[string]map[string]Peer
	// rank orders the instances by when each first appeared, and earlier holds the ranks of
	// the browser before this one: avahi lists what it has to a new browser in no order.
	rank, earlier map[string]uint64
	next          uint64
	why           string // what the last event did, for Recent
}

func newTable(self string) *table {
	return &table{
		self: self, known: map[string]map[string]Peer{}, rank: map[string]uint64{}, earlier: map[string]uint64{},
		next: 0, why: "",
	}
}

// reset forgets what is there, for a new browser, and keeps the order it appeared in.
func (t *table) reset() {
	clear(t.known)

	t.earlier, t.rank = t.rank, map[string]uint64{}
}

// speaker is what tells one speaker from another: its id at its address.
func speaker(peer *Peer) string { return peer.ID + " " + peer.IP.String() }

// newest returns, of the instances that carry a speaker, the one that appeared last, as it
// is on one of its interfaces. ok is false when none carries it.
func (t *table) newest(who string) (Peer, bool) {
	var (
		best  Peer
		found bool
	)

	for inst, ifaces := range t.known {
		for iface := range ifaces {
			peer := ifaces[iface]
			if speaker(&peer) == who && (!found || t.rank[inst] > t.rank[best.Instance]) {
				best, found = peer, true
			}
		}
	}

	return best, found
}

// whyPeer is what the table says of an instance it took.
const whyPeer = "peer"

// whyNoID is why an instance without an id in its TXT is ignored.
const whyNoID = "ignored: no id in TXT"

// resolved applies one resolved instance and returns what changed for the registry.
func (t *table) resolved(iface, inst string, res resolved, usable func(net.IP) bool) []Peer {
	api, _ := strconv.Atoi(res.txt["api"])
	peer := Peer{
		Instance: inst, Host: res.host, IP: res.ip, Port: res.port,
		ID: res.txt["id"], Name: res.txt["name"], Model: res.txt["model"], Firmware: res.txt["fw"], API: api,
	}
	// The address comes from an A record anyone on the LAN can publish, and the
	// device proxy forwards /api/ requests to it: only an on-link address is taken.
	switch {
	case peer.ID == "":
		t.why = whyNoID

		return nil
	case peer.ID == t.self:
		t.why = "ignored: this speaker"

		return nil
	case peer.IP == nil || !usable(peer.IP):
		t.why = "ignored: address not on a local network"

		return nil
	}

	// An instance that comes back as another speaker, or at another address, is no longer
	// the one it was. That is not said as a departure: the instance's records are anyone's
	// to answer for, and a departure from the address that holds an id frees the id for the
	// next to claim it. The device list lets the old entry go when it stops answering.
	var out []Peer

	if was, ok := t.known[inst][iface]; ok && speaker(&was) != speaker(&peer) {
		gone := t.removed(iface, inst)
		for i := range gone {
			if !gone[i].Departure {
				out = append(out, gone[i])
			}
		}
	}

	if t.known[inst] == nil {
		if len(t.known) >= maxPeers {
			t.why = "ignored: peer table full"

			return out
		}

		t.known[inst] = map[string]Peer{}
	}

	if _, ranked := t.rank[inst]; !ranked {
		rank, before := t.earlier[inst]
		if !before {
			t.next++
			rank = t.next
		}

		t.rank[inst] = rank
	}

	t.known[inst][iface] = peer

	if holder, _ := t.newest(speaker(&peer)); holder.Instance != inst {
		t.why = whyPeer + ", but its speaker has a newer instance, " + holder.Instance

		return out
	}

	t.why = whyPeer

	return append(out, peer)
}

// removed applies an instance gone from one interface.
func (t *table) removed(iface, inst string) []Peer {
	ifaces := t.known[inst]

	peer, ok := ifaces[iface]
	if !ok {
		t.why = "gone, was not known"

		return nil
	}

	rank := t.rank[inst]

	delete(ifaces, iface)

	if len(ifaces) == 0 {
		delete(t.known, inst)
		delete(t.rank, inst)
		delete(t.earlier, inst) // back later, it is new
	}

	left, still := t.newest(speaker(&peer))

	switch {
	case !still:
		peer.Departure = true
		t.why = "departed"

		return []Peer{peer}
	case left.Instance == inst:
		t.why = "gone on " + iface + ", still on another interface"
	case t.rank[left.Instance] > rank:
		t.why = "gone, its speaker has a newer instance, " + left.Instance
	default:
		// The newest instance went and an older one is still announced: the speaker is there.
		t.why = "gone, its speaker is still announced as " + left.Instance

		return []Peer{left}
	}

	return nil
}

// all is every speaker once, as its newest instance has it.
func (t *table) all() []Peer {
	var out []Peer

	for inst, ifaces := range t.known {
		told := map[string]bool{}

		for iface := range ifaces {
			peer := ifaces[iface]

			who := speaker(&peer)
			if told[who] {
				continue
			}

			told[who] = true

			if holder, _ := t.newest(who); holder.Instance == inst {
				out = append(out, peer)
			}
		}
	}

	return out
}

// onLink reports whether ip is a unicast address inside one of this host's IPv4
// networks and not one of its own.
func onLink(addr net.IP) bool {
	if addr.IsLoopback() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}

	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && n.Contains(addr) {
			return !n.IP.Equal(addr)
		}
	}

	return false
}
