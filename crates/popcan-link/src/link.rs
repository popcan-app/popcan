use std::collections::{HashMap, VecDeque};
use std::io;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::{Arc, Mutex, RwLock};
use std::time::Duration;

use iroh::endpoint::{Connection, PortmapperConfig, QuicTransportConfig, RecvStream, SendStream, VarInt, presets};
use iroh::{Endpoint, EndpointAddr, PublicKey, RelayConfig, RelayMap, RelayMode, RelayUrl, SecretKey, Watcher};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader, Interest};
use tokio::net::UnixListener;
use tokio::net::unix::{OwnedReadHalf, OwnedWriteHalf};
use tokio::sync::{Notify, OwnedSemaphorePermit, Semaphore, oneshot, watch};
use tokio::time::{Instant, sleep, timeout, timeout_at};

use crate::proto::{self, Allowed, Dial, Refusal, Request, hex, known_alpn};

pub const MAX_STREAMS: usize = 64;
pub const MAX_WAITERS: usize = 32;
pub const MAX_CONTROL: usize = 128;
pub const MAX_PEERS: usize = 64;
pub const MAX_HANDSHAKES: usize = 64;
pub const CONNS_PER_REMOTE: usize = 4;
pub const MAX_EXTRA_RELAYS: usize = 16;
pub const STREAMS_PER_PEER: u32 = 8;
const HANDOFF_WAIT: Duration = Duration::from_secs(10);
const DIAL_WAIT: Duration = Duration::from_secs(30);
const HANDSHAKE_WAIT: Duration = Duration::from_secs(10);
const IDLE_WAIT: Duration = Duration::from_secs(300);
const PEER_IDLE: Duration = Duration::from_secs(30);
const HANGUP_POLL: Duration = Duration::from_millis(250);
const TICKET_POLL: Duration = Duration::from_secs(1);
const REBUILD_DEFER: Duration = Duration::from_secs(24 * 3600);

pub struct Config {
    pub secret: [u8; 32],
    pub bind: SocketAddr,
    pub relay: String,
    pub relay_token: Option<PathBuf>,
    pub portmap: bool,
}

struct Handoff {
    send: SendStream,
    recv: RecvStream,
    remote: String,
    alpn: &'static str,
    permit: StreamPermit,
}

struct StreamPermit {
    _slot: OwnedSemaphorePermit,
    _peer: Option<Arc<()>>,
}

impl Handoff {
    fn refuse(self) {
        refuse_stream(self.send, self.recv);
    }
}

fn refuse_stream(mut send: SendStream, mut recv: RecvStream) {
    let _ = send.reset(VarInt::from_u32(1));
    let _ = recv.stop(VarInt::from_u32(1));
}

type Remotes = Arc<Mutex<HashMap<[u8; 32], usize>>>;

struct RemoteSlot {
    remotes: Remotes,
    key: [u8; 32],
}

impl Drop for RemoteSlot {
    fn drop(&mut self) {
        let mut m = self.remotes.lock().unwrap();
        if let Some(n) = m.get_mut(&self.key) {
            *n -= 1;
            if *n == 0 {
                m.remove(&self.key);
            }
        }
    }
}

#[derive(Default)]
struct Waiters {
    by_alpn: HashMap<&'static str, VecDeque<oneshot::Sender<Handoff>>>,
}

impl Waiters {
    fn purge(&mut self) {
        for q in self.by_alpn.values_mut() {
            q.retain(|tx| !tx.is_closed());
        }
    }

    fn len(&self) -> usize {
        self.by_alpn.values().map(VecDeque::len).sum()
    }
}

pub struct Link {
    cfg: Config,
    id: PublicKey,
    relay_url: RelayUrl,
    endpoint: RwLock<Option<Endpoint>>,
    port: Mutex<Option<u16>>,
    alpns: Mutex<Vec<Allowed>>,
    waiters: Mutex<Waiters>,
    waiter_added: Notify,
    streams: Arc<Semaphore>,
    incoming: Arc<Semaphore>,
    handshakes: Arc<Semaphore>,
    peers: Arc<Semaphore>,
    remotes: Remotes,
    control: Arc<Semaphore>,
    extra: Mutex<Vec<RelayUrl>>,
    token: Mutex<Option<String>>,
    token_changed: Notify,
    stop: watch::Sender<bool>,
}

impl Link {
    pub fn new(cfg: Config) -> Result<Arc<Self>, String> {
        let relay_url: RelayUrl = cfg.relay.parse().map_err(|_| "bad relay url".to_string())?;
        let id = SecretKey::from_bytes(&cfg.secret).public();
        let token = cfg.relay_token.as_ref().and_then(|p| read_ticket(p));
        Ok(Arc::new(Link {
            cfg,
            id,
            relay_url,
            endpoint: RwLock::new(None),
            port: Mutex::new(None),
            alpns: Mutex::new(Vec::new()),
            waiters: Mutex::new(Waiters::default()),
            waiter_added: Notify::new(),
            streams: Arc::new(Semaphore::new(MAX_STREAMS)),
            incoming: Arc::new(Semaphore::new(MAX_STREAMS)),
            handshakes: Arc::new(Semaphore::new(MAX_HANDSHAKES)),
            peers: Arc::new(Semaphore::new(MAX_PEERS)),
            remotes: Arc::new(Mutex::new(HashMap::new())),
            control: Arc::new(Semaphore::new(MAX_CONTROL)),
            extra: Mutex::new(Vec::new()),
            token: Mutex::new(token),
            token_changed: Notify::new(),
            stop: watch::channel(false).0,
        }))
    }

    pub fn id_hex(&self) -> String {
        hex(self.id.as_bytes())
    }

    fn current(&self) -> Option<Endpoint> {
        self.endpoint.read().ok()?.clone()
    }

    fn relay_config(&self, url: RelayUrl) -> RelayConfig {
        let cfg = RelayConfig::from(url);
        match self.token.lock().unwrap().clone() {
            Some(t) => cfg.with_auth_token(t),
            None => cfg,
        }
    }

    fn alpn_bytes(&self) -> Vec<Vec<u8>> {
        self.alpns.lock().unwrap().iter().map(|a| a.alpn.as_bytes().to_vec()).collect()
    }

    fn allows(&self, alpn: &str) -> bool {
        self.alpns.lock().unwrap().iter().any(|a| a.alpn == alpn)
    }

    fn admits(&self, alpn: &str, remote: &[u8; 32]) -> Option<bool> {
        let set = self.alpns.lock().unwrap();
        let a = set.iter().find(|a| a.alpn == alpn)?;
        a.admits(remote).then_some(!a.peers.is_empty())
    }

    fn take_remote(&self, key: [u8; 32]) -> Option<RemoteSlot> {
        let mut m = self.remotes.lock().unwrap();
        let n = m.entry(key).or_insert(0);
        if *n >= CONNS_PER_REMOTE {
            return None;
        }
        *n += 1;
        Some(RemoteSlot { remotes: self.remotes.clone(), key })
    }

    async fn bind(&self) -> Result<Endpoint, String> {
        let mut urls = vec![self.relay_url.clone()];
        urls.extend(self.extra.lock().unwrap().iter().cloned());
        let map: RelayMap = urls.into_iter().map(|u| self.relay_config(u)).collect();
        let transport = QuicTransportConfig::builder()
            .max_concurrent_bidi_streams(VarInt::from_u32(STREAMS_PER_PEER))
            .max_concurrent_uni_streams(VarInt::from_u32(0))
            .build();
        let mut addr = self.cfg.bind;
        if let Some(p) = *self.port.lock().unwrap() {
            addr.set_port(p);
        }
        let mut b = Endpoint::builder(presets::Minimal)
            .secret_key(SecretKey::from_bytes(&self.cfg.secret))
            .relay_mode(RelayMode::Custom(map))
            .transport_config(transport)
            .alpns(self.alpn_bytes())
            .clear_ip_transports()
            .bind_addr(addr)
            .map_err(|_| "bad bind address".to_string())?;
        if !self.cfg.portmap {
            b = b.portmapper_config(PortmapperConfig::Disabled);
        }
        let ep = b.bind().await.map_err(|_| "bind failed".to_string())?;
        if let Some(port) = ep.bound_sockets().first().map(SocketAddr::port) {
            self.port.lock().unwrap().get_or_insert(port);
        }
        Ok(ep)
    }

    pub async fn start(self: &Arc<Self>) -> Result<(), String> {
        let ep = self.bind().await?;
        *self.endpoint.write().unwrap() = Some(ep);
        let me = self.clone();
        tokio::spawn(async move { me.run().await });
        if self.cfg.relay_token.is_some() {
            let me = self.clone();
            tokio::spawn(async move { me.watch_ticket().await });
        }
        Ok(())
    }

    async fn run(self: Arc<Self>) {
        let mut stop = self.stop.subscribe();
        loop {
            let Some(ep) = self.current() else { return };
            let me = self.clone();
            let acceptor = tokio::spawn(me.accept_loop(ep.clone()));
            tokio::select! {
                _ = stop.wait_for(|s| *s) => { acceptor.abort(); return; }
                _ = self.rebuild_due() => {}
            }
            acceptor.abort();
            *self.endpoint.write().unwrap() = None;
            ep.close().await;
            drop(ep);
            loop {
                if *stop.borrow() {
                    return;
                }
                match self.bind().await {
                    Ok(ep) => {
                        *self.endpoint.write().unwrap() = Some(ep.clone());
                        ep.set_alpns(self.alpn_bytes());
                        break;
                    }
                    Err(e) => {
                        eprintln!("popcan-link: rebind: {e}");
                        sleep(Duration::from_secs(1)).await;
                    }
                }
            }
        }
    }

    async fn rebuild_due(&self) {
        self.token_changed.notified().await;
        let deadline = Instant::now() + REBUILD_DEFER;
        while (self.streams.available_permits() < MAX_STREAMS || self.incoming.available_permits() < MAX_STREAMS)
            && Instant::now() < deadline
        {
            sleep(TICKET_POLL).await;
        }
    }

    async fn watch_ticket(self: Arc<Self>) {
        let Some(path) = self.cfg.relay_token.clone() else { return };
        let mut stop = self.stop.subscribe();
        loop {
            tokio::select! {
                _ = stop.wait_for(|s| *s) => return,
                _ = sleep(TICKET_POLL) => {}
            }
            let fresh = read_ticket(&path);
            let changed = {
                let mut t = self.token.lock().unwrap();
                if *t != fresh {
                    *t = fresh;
                    true
                } else {
                    false
                }
            };
            if changed {
                self.token_changed.notify_one();
            }
        }
    }

    pub async fn shutdown(&self) {
        self.stop.send_replace(true);
        let ep = self.endpoint.write().unwrap().take();
        if let Some(ep) = ep {
            let _ = timeout(Duration::from_secs(3), ep.close()).await;
        }
    }

    async fn accept_loop(self: Arc<Self>, ep: Endpoint) {
        while let Some(incoming) = ep.accept().await {
            let Ok(permit) = self.handshakes.clone().try_acquire_owned() else {
                incoming.refuse();
                continue;
            };
            let me = self.clone();
            tokio::spawn(async move {
                let Ok(accepting) = incoming.accept() else { return };
                let Ok(Ok(conn)) = timeout(HANDSHAKE_WAIT, accepting).await else { return };
                drop(permit);
                me.serve_peer(conn).await;
            });
        }
    }

    async fn serve_peer(self: Arc<Self>, conn: Connection) {
        let alpn = std::str::from_utf8(conn.alpn()).ok().and_then(known_alpn);
        let key = *conn.remote_id().as_bytes();
        let Some((alpn, restricted)) = alpn.and_then(|a| Some((a, self.admits(a, &key)?))) else {
            conn.close(VarInt::from_u32(1), b"alpn");
            return;
        };
        let Some(_remote_slot) = self.take_remote(key) else {
            conn.close(VarInt::from_u32(2), b"busy");
            return;
        };
        let _peer_slot = if restricted {
            None
        } else {
            let Ok(p) = self.peers.clone().try_acquire_owned() else {
                conn.close(VarInt::from_u32(2), b"busy");
                return;
            };
            Some(p)
        };
        let remote = hex(&key);
        let busy = Arc::new(());
        loop {
            let (send, recv) = match timeout(PEER_IDLE, conn.accept_bi()).await {
                Ok(Ok(v)) => v,
                Ok(Err(_)) => return,
                Err(_) if Arc::strong_count(&busy) > 1 => continue,
                Err(_) => {
                    conn.close(VarInt::from_u32(0), b"idle");
                    return;
                }
            };
            if self.admits(alpn, &key).is_none() {
                refuse_stream(send, recv);
                conn.close(VarInt::from_u32(1), b"alpn");
                return;
            }
            let Ok(slot) = self.incoming.clone().try_acquire_owned() else {
                refuse_stream(send, recv);
                continue;
            };
            let permit = StreamPermit { _slot: slot, _peer: Some(busy.clone()) };
            let h = Handoff { send, recv, remote: remote.clone(), alpn, permit };
            let me = self.clone();
            tokio::spawn(async move { me.deliver(h).await });
        }
    }

    async fn deliver(&self, mut h: Handoff) {
        let deadline = Instant::now() + HANDOFF_WAIT;
        loop {
            let notified = self.waiter_added.notified();
            tokio::pin!(notified);
            notified.as_mut().enable();
            let tx = {
                let mut w = self.waiters.lock().unwrap();
                w.by_alpn.get_mut(h.alpn).and_then(VecDeque::pop_front)
            };
            match tx {
                Some(tx) => match tx.send(h) {
                    Ok(()) => return,
                    Err(back) => h = back,
                },
                None => {
                    if timeout_at(deadline, notified).await.is_err() {
                        h.refuse();
                        return;
                    }
                }
            }
        }
    }

    fn set_alpns(&self, set: Vec<Allowed>) {
        let names: Vec<&'static str> = set.iter().map(|a| a.alpn).collect();
        *self.alpns.lock().unwrap() = set;
        if let Some(ep) = self.current() {
            ep.set_alpns(self.alpn_bytes());
        }
        self.waiters.lock().unwrap().by_alpn.retain(|a, _| names.contains(a));
    }

    fn status(&self) -> String {
        let (relay, addrs) = match self.current() {
            Some(ep) => {
                let list = ep.home_relay_status().get();
                let relay = list
                    .iter()
                    .find(|s| s.is_connected())
                    .map(|s| if s.url() == &self.relay_url { self.cfg.relay.clone() } else { s.url().to_string() });
                (relay, ep.addr().ip_addrs().copied().collect::<Vec<_>>())
            }
            None => (None, Vec::new()),
        };
        proto::status_line(&self.id_hex(), relay.as_deref(), &addrs)
    }

    pub async fn serve(self: Arc<Self>, listener: UnixListener) {
        let mut stop = self.stop.subscribe();
        loop {
            let accepted = tokio::select! {
                _ = stop.wait_for(|s| *s) => return,
                a = listener.accept() => a,
            };
            let Ok((stream, _)) = accepted else { continue };
            let Ok(permit) = self.control.clone().try_acquire_owned() else { continue };
            let me = self.clone();
            tokio::spawn(async move {
                let _permit = permit;
                let (rd, wr) = stream.into_split();
                me.handle(BufReader::new(rd), wr).await;
            });
        }
    }

    async fn handle(self: Arc<Self>, mut rd: BufReader<OwnedReadHalf>, mut wr: OwnedWriteHalf) {
        loop {
            let line = match timeout(IDLE_WAIT, read_line(&mut rd)).await {
                Ok(Ok(Some(l))) => l,
                Ok(Ok(None)) | Err(_) => return,
                Ok(Err(_)) => {
                    let _ = wr.write_all(Refusal::Unknown.line().as_bytes()).await;
                    return;
                }
            };
            let answer = match proto::parse_request(&line) {
                Err(r) => {
                    let _ = wr.write_all(r.line().as_bytes()).await;
                    return;
                }
                Ok(Request::Status) => self.status(),
                Ok(Request::Allow(set)) => {
                    let line = proto::allow_line(&set);
                    self.set_alpns(set);
                    line
                }
                Ok(Request::Accept(alpn)) => return self.accept(alpn, rd, wr).await,
                Ok(Request::Dial(d)) => return self.dial(d, rd, wr).await,
            };
            if wr.write_all(answer.as_bytes()).await.is_err() {
                return;
            }
        }
    }

    async fn accept(&self, alpn: &'static str, mut rd: BufReader<OwnedReadHalf>, mut wr: OwnedWriteHalf) {
        if !self.allows(alpn) {
            let _ = wr.write_all(Refusal::Alpn.line().as_bytes()).await;
            return;
        }
        let (tx, mut rx) = oneshot::channel();
        let queued = {
            let mut w = self.waiters.lock().unwrap();
            w.purge();
            if w.len() >= MAX_WAITERS {
                false
            } else {
                w.by_alpn.entry(alpn).or_default().push_back(tx);
                true
            }
        };
        if !queued {
            let _ = wr.write_all(Refusal::Busy.line().as_bytes()).await;
            return;
        }
        self.waiter_added.notify_waiters();
        let mut probe = [0u8; 1];
        tokio::select! {
            biased;
            got = &mut rx => match got {
                Ok(h) => {
                    if wr.write_all(proto::header_line(h.alpn, &h.remote).as_bytes()).await.is_err() {
                        h.refuse();
                        return;
                    }
                    pipe(h.send, h.recv, rd, wr, h.permit, None).await;
                }
                Err(_) => {
                    let _ = wr.write_all(Refusal::Alpn.line().as_bytes()).await;
                }
            },
            _ = rd.read(&mut probe) => {
                rx.close();
                if let Ok(h) = rx.try_recv() {
                    h.refuse();
                }
            }
        }
    }

    async fn dial(&self, d: Dial, mut rd: BufReader<OwnedReadHalf>, mut wr: OwnedWriteHalf) {
        let refuse = |r: Refusal| r.line();
        let Some(ep) = self.current() else {
            let _ = wr.write_all(refuse(Refusal::Closed).as_bytes()).await;
            return;
        };
        let Ok(id) = PublicKey::from_bytes(&d.id) else {
            let _ = wr.write_all(refuse(Refusal::Args).as_bytes()).await;
            return;
        };
        let Ok(permit) = self.streams.clone().try_acquire_owned() else {
            let _ = wr.write_all(refuse(Refusal::Busy).as_bytes()).await;
            return;
        };
        let mut addr = EndpointAddr::new(id);
        if let Some(r) = &d.relay {
            let Ok(url) = r.parse::<RelayUrl>() else {
                let _ = wr.write_all(refuse(Refusal::Args).as_bytes()).await;
                return;
            };
            if url != self.relay_url {
                let insert = {
                    let mut extra = self.extra.lock().unwrap();
                    if extra.contains(&url) {
                        Some(false)
                    } else if extra.len() >= MAX_EXTRA_RELAYS {
                        None
                    } else {
                        extra.push(url.clone());
                        Some(true)
                    }
                };
                match insert {
                    None => {
                        let _ = wr.write_all(refuse(Refusal::Busy).as_bytes()).await;
                        return;
                    }
                    Some(true) => {
                        ep.insert_relay(url.clone(), Arc::new(self.relay_config(url.clone()))).await;
                    }
                    Some(false) => {}
                }
            }
            addr = addr.with_relay_url(url);
        }
        for a in &d.addrs {
            addr = addr.with_ip_addr(*a);
        }
        let alpn = d.alpn;
        let open = timeout(DIAL_WAIT, async {
            let conn = ep.connect(addr, alpn.as_bytes()).await.ok()?;
            let (send, recv) = conn.open_bi().await.ok()?;
            Some((conn, send, recv))
        });
        let opened = tokio::select! {
            o = open => o,
            _ = client_gone(&mut rd) => return,
        };
        let Ok(Some((conn, send, recv))) = opened else {
            let _ = wr.write_all(refuse(Refusal::Dial).as_bytes()).await;
            return;
        };
        if conn.remote_id() != id {
            conn.close(VarInt::from_u32(1), b"peer");
            let _ = wr.write_all(refuse(Refusal::Dial).as_bytes()).await;
            return;
        }
        let header = proto::header_line(alpn, &hex(conn.remote_id().as_bytes()));
        if wr.write_all(header.as_bytes()).await.is_err() {
            conn.close(VarInt::from_u32(0), b"gone");
            return;
        }
        pipe(send, recv, rd, wr, StreamPermit { _slot: permit, _peer: None }, Some(conn)).await;
    }
}

async fn client_gone(rd: &mut BufReader<OwnedReadHalf>) {
    if rd.fill_buf().await.is_ok_and(|b| !b.is_empty()) {
        std::future::pending::<()>().await;
    }
}

async fn pipe(
    mut send: SendStream,
    recv: RecvStream,
    mut rd: BufReader<OwnedReadHalf>,
    wr: OwnedWriteHalf,
    permit: StreamPermit,
    conn: Option<Connection>,
) {
    let up = async {
        match tokio::io::copy_buf(&mut rd, &mut send).await {
            Ok(_) => {
                let _ = send.finish();
                let _ = timeout(DIAL_WAIT, send.stopped()).await;
            }
            Err(_) => {
                let _ = send.reset(VarInt::from_u32(0));
            }
        }
    };
    tokio::pin!(up);
    let down = drain(recv, wr);
    tokio::pin!(down);
    tokio::select! {
        _ = &mut up => {
            down.await;
        }
        end = &mut down => match end {
            End::Finished => up.await,
            End::HungUp => {
                let _ = timeout(DIAL_WAIT, up).await;
            }
            End::Lost => {}
        },
    }
    if let Some(c) = conn {
        c.close(VarInt::from_u32(0), b"done");
    }
    drop(permit);
}

enum End {
    Finished,
    HungUp,
    Lost,
}

async fn drain(mut recv: RecvStream, mut wr: OwnedWriteHalf) -> End {
    let mut buf = vec![0u8; 16 * 1024];
    loop {
        tokio::select! {
            got = recv.read(&mut buf) => match got {
                Ok(Some(n)) => {
                    if wr.write_all(&buf[..n]).await.is_err() {
                        let _ = recv.stop(VarInt::from_u32(0));
                        return End::HungUp;
                    }
                }
                Ok(None) => {
                    let _ = wr.shutdown().await;
                    return End::Finished;
                }
                Err(_) => return End::Lost,
            },
            _ = sleep(HANGUP_POLL) => {
                if wr.ready(Interest::WRITABLE).await.is_ok_and(|r| r.is_write_closed()) {
                    let _ = recv.stop(VarInt::from_u32(0));
                    return End::HungUp;
                }
            }
        }
    }
}

async fn read_line(rd: &mut BufReader<OwnedReadHalf>) -> io::Result<Option<Vec<u8>>> {
    let mut line = Vec::new();
    loop {
        let buf = rd.fill_buf().await?;
        if buf.is_empty() {
            return Ok(if line.is_empty() { None } else { Some(line) });
        }
        if let Some(i) = buf.iter().position(|b| *b == b'\n') {
            line.extend_from_slice(&buf[..=i]);
            rd.consume(i + 1);
            return Ok(Some(line));
        }
        let n = buf.len();
        line.extend_from_slice(buf);
        rd.consume(n);
        if line.len() > proto::MAX_LINE {
            return Err(io::Error::from(io::ErrorKind::InvalidData));
        }
    }
}

fn read_ticket(path: &std::path::Path) -> Option<String> {
    let f = std::fs::File::open(path).ok()?;
    let mut buf = Vec::with_capacity(proto::MAX_TICKET + 2);
    std::io::Read::read_to_end(&mut std::io::Read::take(f, proto::MAX_TICKET as u64 + 2), &mut buf).ok()?;
    proto::parse_ticket_file(&buf)
}

#[cfg(test)]
mod tests;
