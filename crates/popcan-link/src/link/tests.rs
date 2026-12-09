use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::Duration;

use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{UnixListener, UnixStream};
use tokio::time::timeout;

use super::{Config, Link, MAX_WAITERS};

const JOIN: &str = "popcan/join/1";
const MESH: &str = "popcan/mesh/1";
const DEAD_RELAY: &str = "http://127.0.0.1:1";

static NEXT: AtomicU32 = AtomicU32::new(0);

struct Node {
    link: Arc<Link>,
    socket: PathBuf,
    addr: SocketAddr,
}

impl Drop for Node {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.socket);
    }
}

fn temp(name: &str) -> PathBuf {
    let n = NEXT.fetch_add(1, Ordering::Relaxed);
    std::env::temp_dir().join(format!("pl-{}-{n}-{name}", std::process::id()))
}

async fn node_with(seed: u8, relay_token: Option<PathBuf>) -> Node {
    let link = Link::new(Config {
        secret: [seed; 32],
        bind: "127.0.0.1:0".parse().unwrap(),
        relay: DEAD_RELAY.into(),
        relay_token,
        portmap: false,
    })
    .unwrap();
    link.start().await.unwrap();
    let socket = temp("s");
    tokio::spawn(link.clone().serve(UnixListener::bind(&socket).unwrap()));
    let addr = SocketAddr::from(([127, 0, 0, 1], link.port.lock().unwrap().unwrap()));
    Node { link, socket, addr }
}

async fn node(seed: u8) -> Node {
    node_with(seed, None).await
}

async fn line(c: &mut UnixStream) -> String {
    let mut out = Vec::new();
    let mut b = [0u8; 1];
    while let Ok(1) = timeout(Duration::from_secs(40), c.read(&mut b)).await.unwrap() {
        out.push(b[0]);
        if b[0] == b'\n' {
            break;
        }
    }
    String::from_utf8(out).unwrap()
}

impl Node {
    async fn open(&self, request: &str) -> UnixStream {
        let mut c = UnixStream::connect(&self.socket).await.unwrap();
        c.write_all(format!("{request}\n").as_bytes()).await.unwrap();
        c
    }

    async fn ask(&self, request: &str) -> String {
        line(&mut self.open(request).await).await
    }

    fn dial(&self, alpn: &str) -> String {
        format!("DIAL {} {alpn} {}", self.link.id_hex(), self.addr)
    }

    fn dial_to(&self, to: &Node, alpn: &str) -> String {
        to.dial(alpn)
    }

    async fn wait_waiters(&self, n: usize) {
        timeout(Duration::from_secs(10), async {
            while self.link.waiters.lock().unwrap().len() != n {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .unwrap();
    }

    async fn wait_streams(&self, free: usize) {
        timeout(Duration::from_secs(20), async {
            while self.link.streams.available_permits() != free {
                tokio::time::sleep(Duration::from_millis(5)).await;
            }
        })
        .await
        .unwrap();
    }
}

fn header(alpn: &str, remote: &Node) -> String {
    format!("{{\"alpn\":\"{alpn}\",\"remote\":\"{}\",\"v\":3}}\n", remote.link.id_hex())
}

#[tokio::test(flavor = "multi_thread")]
async fn status_without_a_relay() {
    let a = node(1).await;
    let mut c = a.open("STATUS").await;
    for _ in 0..2 {
        let got = line(&mut c).await;
        assert!(got.contains(&format!("\"id\":\"{}\",\"relay\":null,\"v\":3}}", a.link.id_hex())), "{got}");
        c.write_all(b"STATUS\n").await.unwrap();
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn bytes_both_ways_with_authenticated_headers() {
    let (a, b) = (node(2).await, node(3).await);
    assert_eq!(a.ask(&format!("ALLOW {JOIN}")).await, format!("{{\"alpns\":[\"{JOIN}\"],\"v\":3}}\n"));
    let mut accepted = a.open(&format!("ACCEPT {JOIN}")).await;
    a.wait_waiters(1).await;
    let mut dialed = b.open(&a.dial(JOIN)).await;
    assert_eq!(line(&mut dialed).await, header(JOIN, &a));
    let big = vec![7u8; 1 << 20];
    let sent = big.clone();
    let up = tokio::spawn(async move {
        dialed.write_all(&sent).await.unwrap();
        dialed.shutdown().await.unwrap();
        let mut back = Vec::new();
        dialed.read_to_end(&mut back).await.unwrap();
        back
    });
    assert_eq!(line(&mut accepted).await, header(JOIN, &b));
    let mut got = Vec::new();
    accepted.read_to_end(&mut got).await.unwrap();
    assert!(got == big);
    accepted.write_all(b"pong").await.unwrap();
    drop(accepted);
    assert_eq!(up.await.unwrap(), b"pong");
    a.wait_streams(super::MAX_STREAMS).await;
    b.wait_streams(super::MAX_STREAMS).await;
}

#[tokio::test(flavor = "multi_thread")]
async fn a_full_close_frees_the_stream_on_both_sides() {
    let (a, b) = (node(4).await, node(5).await);
    a.ask(&format!("ALLOW {JOIN}")).await;
    let mut accepted = a.open(&format!("ACCEPT {JOIN}")).await;
    a.wait_waiters(1).await;
    let mut dialed = b.open(&a.dial(JOIN)).await;
    line(&mut dialed).await;
    dialed.write_all(b"x").await.unwrap();
    line(&mut accepted).await;
    drop(dialed);
    b.wait_streams(super::MAX_STREAMS).await;
    let mut rest = Vec::new();
    timeout(Duration::from_secs(20), accepted.read_to_end(&mut rest)).await.unwrap().unwrap();
    assert_eq!(rest, b"x");
}

#[tokio::test(flavor = "multi_thread")]
async fn alpns_are_closed_until_allowed() {
    let (a, b) = (node(6).await, node(7).await);
    assert_eq!(a.ask(&format!("ACCEPT {JOIN}")).await, "{\"error\":\"alpn\"}\n");
    assert_eq!(b.ask(&a.dial(JOIN)).await, "{\"error\":\"dial\"}\n");
    a.ask(&format!("ALLOW {JOIN}")).await;
    assert_eq!(b.ask(&a.dial(MESH)).await, "{\"error\":\"dial\"}\n");
    let mut waiting = a.open(&format!("ACCEPT {JOIN}")).await;
    a.wait_waiters(1).await;
    assert_eq!(a.ask("ALLOW").await, "{\"alpns\":[],\"v\":3}\n");
    assert_eq!(line(&mut waiting).await, "{\"error\":\"alpn\"}\n");
    assert_eq!(b.ask(&a.dial(JOIN)).await, "{\"error\":\"dial\"}\n");
}

#[tokio::test(flavor = "multi_thread")]
async fn a_peer_with_another_key_is_refused() {
    let (a, b, c) = (node(8).await, node(9).await, node(10).await);
    a.ask(&format!("ALLOW {JOIN}")).await;
    let _accepting = a.open(&format!("ACCEPT {JOIN}")).await;
    let wrong = format!("DIAL {} {JOIN} {}", c.link.id_hex(), a.addr);
    assert_eq!(b.ask(&wrong).await, "{\"error\":\"dial\"}\n");
}

#[tokio::test(flavor = "multi_thread")]
async fn hostile_lines_close_the_connection() {
    let a = node(11).await;
    for raw in [vec![b'A'; 5000], b"STATUS\0\n".to_vec(), b"DROP TABLE\n".to_vec(), vec![0xff; 2000]] {
        let mut c = UnixStream::connect(&a.socket).await.unwrap();
        let _ = c.write_all(&raw).await;
        assert_eq!(line(&mut c).await, "{\"error\":\"unknown\"}\n");
        assert_eq!(line(&mut c).await, "");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn waiters_are_capped_and_forgotten_when_they_leave() {
    let a = node(12).await;
    a.ask(&format!("ALLOW {JOIN}")).await;
    let mut held = Vec::new();
    for _ in 0..MAX_WAITERS {
        held.push(a.open(&format!("ACCEPT {JOIN}")).await);
    }
    a.wait_waiters(MAX_WAITERS).await;
    assert_eq!(a.ask(&format!("ACCEPT {JOIN}")).await, "{\"error\":\"busy\"}\n");
    held.clear();
    timeout(Duration::from_secs(10), async {
        loop {
            a.link.waiters.lock().unwrap().purge();
            if a.link.waiters.lock().unwrap().len() == 0 {
                return;
            }
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    })
    .await
    .unwrap();
}

#[tokio::test(flavor = "multi_thread")]
async fn a_new_ticket_rebinds_and_keeps_the_allowed_alpns() {
    let ticket = temp("t");
    let a = node_with(13, Some(ticket.clone())).await;
    let b = node(14).await;
    a.ask(&format!("ALLOW {JOIN}")).await;
    let before = a.link.current().unwrap();
    std::fs::write(&ticket, "fresh\n").unwrap();
    timeout(Duration::from_secs(30), before.closed()).await.unwrap();
    drop(before);
    timeout(Duration::from_secs(10), async {
        while a.link.current().is_none() {
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    })
    .await
    .unwrap();
    assert_eq!(a.link.token.lock().unwrap().as_deref(), Some("fresh"));
    let mut accepted = a.open(&format!("ACCEPT {JOIN}")).await;
    let mut dialed = b.open(&a.dial(JOIN)).await;
    assert_eq!(line(&mut dialed).await, header(JOIN, &a));
    dialed.write_all(b"x").await.unwrap();
    assert_eq!(line(&mut accepted).await, header(JOIN, &b));
    let _ = std::fs::remove_file(&ticket);
}

async fn wait_remotes(n: &Node, want: usize) {
    timeout(Duration::from_secs(20), async {
        while n.link.remotes.lock().unwrap().values().sum::<usize>() != want {
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    })
    .await
    .unwrap();
}

#[tokio::test(flavor = "multi_thread")]
async fn a_restricted_alpn_closes_strangers_before_they_hold_a_slot() {
    let (a, b, stranger) = (node(15).await, node(16).await, node(17).await);
    let allow = format!("ALLOW {MESH}={}", b.link.id_hex());
    assert_eq!(a.ask(&allow).await, format!("{{\"alpns\":[\"{MESH}={}\"],\"v\":3}}\n", b.link.id_hex()));
    let mut accepted = a.open(&format!("ACCEPT {MESH}")).await;
    a.wait_waiters(1).await;
    for _ in 0..3 {
        let mut c = stranger.open(&stranger.dial_to(&a, MESH)).await;
        let _ = c.write_all(b"x").await;
        let mut rest = String::new();
        let _ = timeout(Duration::from_secs(20), c.read_to_string(&mut rest)).await.unwrap();
        assert!(!rest.contains("\n{"), "{rest}");
    }
    a.wait_waiters(1).await;
    assert!(a.link.remotes.lock().unwrap().is_empty());
    assert_eq!(a.link.peers.available_permits(), super::MAX_PEERS);
    let mut dialed = b.open(&b.dial_to(&a, MESH)).await;
    assert_eq!(line(&mut dialed).await, header(MESH, &a));
    dialed.write_all(b"x").await.unwrap();
    assert_eq!(line(&mut accepted).await, header(MESH, &b));
    assert_eq!(a.link.peers.available_permits(), super::MAX_PEERS);
}

#[tokio::test(flavor = "multi_thread")]
async fn one_remote_holds_a_few_connections_and_incoming_streams_spare_dials() {
    let (a, b) = (node(18).await, node(19).await);
    a.ask(&format!("ALLOW {JOIN}")).await;
    let mut held = Vec::new();
    for _ in 0..super::CONNS_PER_REMOTE + 2 {
        let accepted = a.open(&format!("ACCEPT {JOIN}")).await;
        a.wait_waiters(1).await;
        let mut dialed = b.open(&b.dial_to(&a, JOIN)).await;
        if line(&mut dialed).await.is_empty() {
            continue;
        }
        let _ = dialed.write_all(b"x").await;
        held.push((accepted, dialed));
    }
    wait_remotes(&a, super::CONNS_PER_REMOTE).await;
    let mut delivered = 0;
    for (accepted, _) in &mut held {
        if timeout(Duration::from_secs(12), line(accepted)).await.is_ok_and(|l| l == header(JOIN, &b)) {
            delivered += 1;
        }
    }
    assert_eq!(delivered, super::CONNS_PER_REMOTE);
    assert_eq!(a.link.incoming.available_permits(), super::MAX_STREAMS - super::CONNS_PER_REMOTE);
    assert_eq!(a.link.streams.available_permits(), super::MAX_STREAMS);
    assert_eq!(a.link.peers.available_permits(), super::MAX_PEERS - super::CONNS_PER_REMOTE);
}
