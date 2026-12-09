use std::net::{IpAddr, SocketAddr};

pub const VERSION: u32 = 3;
pub const MAX_LINE: usize = 1024;
pub const MAX_HINTS: usize = 8;
pub const MAX_URL: usize = 256;
pub const MAX_ALLOWED_PEERS: usize = 8;
pub const ALPNS: [&str; 2] = ["popcan/join/1", "popcan/mesh/1"];

#[derive(Debug, PartialEq, Eq)]
pub enum Request {
    Status,
    Allow(Vec<Allowed>),
    Accept(&'static str),
    Dial(Dial),
}

#[derive(Debug, PartialEq, Eq, Clone)]
pub struct Allowed {
    pub alpn: &'static str,
    pub peers: Vec<[u8; 32]>,
}

impl Allowed {
    pub fn admits(&self, remote: &[u8; 32]) -> bool {
        self.peers.is_empty() || self.peers.contains(remote)
    }

    pub fn text(&self) -> String {
        if self.peers.is_empty() {
            return self.alpn.to_string();
        }
        let ids = self.peers.iter().map(|p| hex(p)).collect::<Vec<_>>().join(",");
        format!("{}={ids}", self.alpn)
    }
}

#[derive(Debug, PartialEq, Eq)]
pub struct Dial {
    pub id: [u8; 32],
    pub alpn: &'static str,
    pub relay: Option<String>,
    pub addrs: Vec<SocketAddr>,
}

#[derive(Debug, PartialEq, Eq, Clone, Copy)]
pub enum Refusal {
    Unknown,
    Alpn,
    Args,
    Busy,
    Dial,
    Closed,
}

impl Refusal {
    pub fn code(self) -> &'static str {
        match self {
            Refusal::Unknown => "unknown",
            Refusal::Alpn => "alpn",
            Refusal::Args => "args",
            Refusal::Busy => "busy",
            Refusal::Dial => "dial",
            Refusal::Closed => "closed",
        }
    }

    pub fn line(self) -> String {
        format!("{{\"error\":{}}}\n", json_str(self.code()))
    }
}

pub fn known_alpn(s: &str) -> Option<&'static str> {
    ALPNS.iter().copied().find(|a| *a == s)
}

pub fn parse_request(line: &[u8]) -> Result<Request, Refusal> {
    if line.len() > MAX_LINE || !line.is_ascii() {
        return Err(Refusal::Unknown);
    }
    let text = std::str::from_utf8(line).map_err(|_| Refusal::Unknown)?;
    let text = text.strip_suffix('\n').ok_or(Refusal::Unknown)?;
    if text.bytes().any(|b| b.is_ascii_control()) {
        return Err(Refusal::Unknown);
    }
    let mut parts = text.split(' ');
    let verb = parts.next().unwrap_or("");
    let args: Vec<&str> = parts.collect();
    if args.iter().any(|a| a.is_empty()) {
        return Err(Refusal::Args);
    }
    match verb {
        "STATUS" if args.is_empty() => Ok(Request::Status),
        "ALLOW" => {
            let mut set: Vec<Allowed> = Vec::with_capacity(ALPNS.len());
            for a in args {
                let item = parse_allowed(a)?;
                match set.iter().find(|x| x.alpn == item.alpn) {
                    Some(x) if *x == item => {}
                    Some(_) => return Err(Refusal::Args),
                    None => set.push(item),
                }
            }
            set.sort_unstable_by_key(|x| x.alpn);
            Ok(Request::Allow(set))
        }
        "ACCEPT" if args.len() == 1 => Ok(Request::Accept(known_alpn(args[0]).ok_or(Refusal::Alpn)?)),
        "DIAL" if args.len() >= 2 => parse_dial(&args).map(Request::Dial),
        _ => Err(Refusal::Unknown),
    }
}

fn parse_allowed(item: &str) -> Result<Allowed, Refusal> {
    let (name, ids) = match item.split_once('=') {
        Some((n, i)) => (n, Some(i)),
        None => (item, None),
    };
    let alpn = known_alpn(name).ok_or(Refusal::Alpn)?;
    let mut peers = Vec::new();
    for s in ids.into_iter().flat_map(|i| i.split(',')) {
        let id = parse_hex32(s).ok_or(Refusal::Args)?;
        if peers.contains(&id) {
            continue;
        }
        if peers.len() == MAX_ALLOWED_PEERS {
            return Err(Refusal::Args);
        }
        peers.push(id);
    }
    peers.sort_unstable();
    Ok(Allowed { alpn, peers })
}

fn parse_dial(args: &[&str]) -> Result<Dial, Refusal> {
    let id = parse_hex32(args[0]).ok_or(Refusal::Args)?;
    let alpn = known_alpn(args[1]).ok_or(Refusal::Alpn)?;
    let mut relay = None;
    let mut addrs = Vec::new();
    for a in &args[2..] {
        if a.contains("://") {
            if relay.is_some() || !relay_url_ok(a) {
                return Err(Refusal::Args);
            }
            relay = Some((*a).to_string());
        } else {
            let addr: SocketAddr = a.parse().map_err(|_| Refusal::Args)?;
            if addr.port() == 0 || addrs.len() == MAX_HINTS || addrs.contains(&addr) {
                return Err(Refusal::Args);
            }
            addrs.push(addr);
        }
    }
    Ok(Dial { id, alpn, relay, addrs })
}

pub fn parse_hex32(s: &str) -> Option<[u8; 32]> {
    let b = s.as_bytes();
    if b.len() != 64 {
        return None;
    }
    let mut out = [0u8; 32];
    for (i, pair) in b.chunks(2).enumerate() {
        out[i] = (nibble(pair[0])? << 4) | nibble(pair[1])?;
    }
    Some(out)
}

fn nibble(c: u8) -> Option<u8> {
    match c {
        b'0'..=b'9' => Some(c - b'0'),
        b'a'..=b'f' => Some(c - b'a' + 10),
        _ => None,
    }
}

pub fn hex(b: &[u8]) -> String {
    const DIGITS: &[u8; 16] = b"0123456789abcdef";
    let mut s = String::with_capacity(b.len() * 2);
    for x in b {
        s.push(DIGITS[(x >> 4) as usize] as char);
        s.push(DIGITS[(x & 15) as usize] as char);
    }
    s
}

pub fn relay_url_ok(s: &str) -> bool {
    if s.len() > MAX_URL
        || !s.is_ascii()
        || s.bytes().any(|b| b.is_ascii_control() || b == b' ' || b == b'"' || b == b'\\')
    {
        return false;
    }
    let (scheme, rest) = match s.split_once("://") {
        Some(v) => v,
        None => return false,
    };
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    if authority.is_empty() || authority.contains('@') {
        return false;
    }
    let host = host_of(authority);
    if host.is_empty() {
        return false;
    }
    match scheme {
        "https" => true,
        "http" => loopback(host),
        _ => false,
    }
}

fn host_of(authority: &str) -> &str {
    if let Some(rest) = authority.strip_prefix('[') {
        return rest.split(']').next().unwrap_or("");
    }
    authority.rsplit_once(':').map_or(authority, |(h, _)| h)
}

fn loopback(host: &str) -> bool {
    if host.eq_ignore_ascii_case("localhost") {
        return true;
    }
    host.parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

pub fn json_str(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    out.push('"');
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

pub fn status_line(id: &str, relay: Option<&str>, addrs: &[SocketAddr]) -> String {
    let mut a: Vec<String> = addrs.iter().map(|x| x.to_string()).collect();
    a.sort();
    a.dedup();
    a.truncate(MAX_HINTS);
    let addrs = a.iter().map(|x| json_str(x)).collect::<Vec<_>>().join(",");
    let relay = relay.map_or_else(|| "null".to_string(), json_str);
    format!("{{\"addrs\":[{addrs}],\"id\":{},\"relay\":{relay},\"v\":{VERSION}}}\n", json_str(id))
}

pub fn allow_line(set: &[Allowed]) -> String {
    let list = set.iter().map(|a| json_str(&a.text())).collect::<Vec<_>>().join(",");
    format!("{{\"alpns\":[{list}],\"v\":{VERSION}}}\n")
}

pub fn header_line(alpn: &str, remote: &str) -> String {
    format!("{{\"alpn\":{},\"remote\":{},\"v\":{VERSION}}}\n", json_str(alpn), json_str(remote))
}

pub fn parse_key_file(raw: &[u8]) -> Option<[u8; 32]> {
    let text = raw.strip_suffix(b"\n")?;
    parse_hex32(std::str::from_utf8(text).ok()?)
}

pub const MAX_TICKET: usize = 256;

pub fn parse_ticket_file(raw: &[u8]) -> Option<String> {
    let text = raw.strip_suffix(b"\n")?;
    if text.is_empty() || text.len() > MAX_TICKET {
        return None;
    }
    if !text.iter().all(|b| b.is_ascii_alphanumeric() || *b == b'-' || *b == b'_') {
        return None;
    }
    String::from_utf8(text.to_vec()).ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    const ID: &str = "3b6a27bcceb6a42d62a3a8d02a6f0d73653215771de243a63ac048a18b59da29";

    #[test]
    fn requests() {
        assert_eq!(parse_request(b"STATUS\n"), Ok(Request::Status));
        assert_eq!(parse_request(b"ALLOW\n"), Ok(Request::Allow(vec![])));
        let open = |alpn| Allowed { alpn, peers: vec![] };
        assert_eq!(
            parse_request(b"ALLOW popcan/mesh/1 popcan/join/1 popcan/mesh/1\n"),
            Ok(Request::Allow(vec![open("popcan/join/1"), open("popcan/mesh/1")]))
        );
        let other = "00".repeat(32);
        let line = format!("ALLOW popcan/mesh/1={ID},{other},{ID} popcan/join/1\n");
        let want = Allowed { alpn: "popcan/mesh/1", peers: vec![[0; 32], parse_hex32(ID).unwrap()] };
        assert_eq!(parse_request(line.as_bytes()), Ok(Request::Allow(vec![open("popcan/join/1"), want.clone()])));
        assert_eq!(want.text(), format!("popcan/mesh/1={other},{ID}"));
        assert!(want.admits(&[0; 32]) && !want.admits(&[1; 32]) && open("popcan/join/1").admits(&[1; 32]));
        assert_eq!(parse_request(b"ACCEPT popcan/join/1\n"), Ok(Request::Accept("popcan/join/1")));
        let line = format!("DIAL {ID} popcan/join/1 https://relay.example.net/ 192.0.2.1:7000 [2001:db8::1]:7000\n");
        match parse_request(line.as_bytes()) {
            Ok(Request::Dial(d)) => {
                assert_eq!(hex(&d.id), ID);
                assert_eq!(d.alpn, "popcan/join/1");
                assert_eq!(d.relay.as_deref(), Some("https://relay.example.net/"));
                assert_eq!(d.addrs.len(), 2);
            }
            other => panic!("{other:?}"),
        }
    }

    #[test]
    fn hostile_requests() {
        let long = format!("STATUS{}\n", " ".repeat(MAX_LINE));
        let upper = format!("DIAL {} popcan/join/1\n", ID.to_uppercase());
        let two_relays = format!("DIAL {ID} popcan/join/1 https://a.example https://b.example\n");
        let http_relay = format!("DIAL {ID} popcan/join/1 http://relay.example.net\n");
        let port0 = format!("DIAL {ID} popcan/join/1 192.0.2.1:0\n");
        let hints = (1..=9).map(|i| format!(" 192.0.2.{i}:1")).collect::<String>();
        let many = format!("DIAL {ID} popcan/join/1{hints}\n");
        let dup = format!("DIAL {ID} popcan/join/1 192.0.2.1:1 192.0.2.1:1\n");
        let empty = "ALLOW popcan/mesh/1=\n".to_string();
        let comma = format!("ALLOW popcan/mesh/1={ID},\n");
        let clash = format!("ALLOW popcan/mesh/1={ID} popcan/mesh/1\n");
        let unknown = format!("ALLOW h3={ID}\n");
        let nine = (1..=9u8).map(|i| hex(&[i; 32])).collect::<Vec<_>>().join(",");
        let too_many = format!("ALLOW popcan/mesh/1={nine}\n");
        let upper_peer = format!("ALLOW popcan/mesh/1={}\n", ID.to_uppercase());
        let cases: Vec<(&[u8], Refusal)> = vec![
            (b"STATUS", Refusal::Unknown),
            (b"status\n", Refusal::Unknown),
            (b"STATUS \n", Refusal::Args),
            (b"STATUS\r\n", Refusal::Unknown),
            (b"STATUS x\n", Refusal::Unknown),
            (b"\n", Refusal::Unknown),
            (b"ALLOW popcan/join/2\n", Refusal::Alpn),
            (b"ALLOW a b c\n", Refusal::Alpn),
            (b"ACCEPT\n", Refusal::Unknown),
            (b"ACCEPT h3\n", Refusal::Alpn),
            (b"ACCEPT popcan/join/1  \n", Refusal::Args),
            (b"DIAL\n", Refusal::Unknown),
            (b"DIAL zz popcan/join/1\n", Refusal::Args),
            (b"STATUS\xff\n", Refusal::Unknown),
            (b"STATUS\x00\n", Refusal::Unknown),
            (long.as_bytes(), Refusal::Unknown),
            (upper.as_bytes(), Refusal::Args),
            (two_relays.as_bytes(), Refusal::Args),
            (http_relay.as_bytes(), Refusal::Args),
            (port0.as_bytes(), Refusal::Args),
            (many.as_bytes(), Refusal::Args),
            (dup.as_bytes(), Refusal::Args),
            (empty.as_bytes(), Refusal::Args),
            (comma.as_bytes(), Refusal::Args),
            (clash.as_bytes(), Refusal::Args),
            (unknown.as_bytes(), Refusal::Alpn),
            (too_many.as_bytes(), Refusal::Args),
            (upper_peer.as_bytes(), Refusal::Args),
        ];
        for (line, want) in cases {
            assert_eq!(parse_request(line), Err(want), "{:?}", String::from_utf8_lossy(line));
        }
    }

    #[test]
    fn relay_urls() {
        for ok in [
            "https://relay.example.net",
            "https://relay.example.net:8443/",
            "http://127.0.0.1:3340",
            "http://[::1]:3340/",
            "http://localhost:1",
        ] {
            assert!(relay_url_ok(ok), "{ok}");
        }
        for bad in [
            "http://relay.example.net",
            "http://192.0.2.1",
            "ftp://127.0.0.1",
            "https://",
            "https://user@relay.example.net",
            "https://relay.example.net/\"",
            "relay.example.net",
            "http://127.0.0.1.example.net",
        ] {
            assert!(!relay_url_ok(bad), "{bad}");
        }
        assert!(!relay_url_ok(&format!("https://{}.example", "a".repeat(MAX_URL))));
    }

    #[test]
    fn answers_are_canonical() {
        let addrs: Vec<SocketAddr> = vec!["192.0.2.2:5".parse().unwrap(), "192.0.2.1:5".parse().unwrap()];
        assert_eq!(
            status_line(ID, None, &addrs),
            format!("{{\"addrs\":[\"192.0.2.1:5\",\"192.0.2.2:5\"],\"id\":\"{ID}\",\"relay\":null,\"v\":3}}\n")
        );
        assert_eq!(
            status_line(ID, Some("http://127.0.0.1:1"), &[]),
            format!("{{\"addrs\":[],\"id\":\"{ID}\",\"relay\":\"http://127.0.0.1:1\",\"v\":3}}\n")
        );
        let join = Allowed { alpn: "popcan/join/1", peers: vec![] };
        assert_eq!(allow_line(&[join]), "{\"alpns\":[\"popcan/join/1\"],\"v\":3}\n");
        let mesh = Allowed { alpn: "popcan/mesh/1", peers: vec![[0xab; 32]] };
        assert_eq!(allow_line(&[mesh]), format!("{{\"alpns\":[\"popcan/mesh/1={}\"],\"v\":3}}\n", "ab".repeat(32)));
        assert_eq!(
            header_line("popcan/join/1", ID),
            format!("{{\"alpn\":\"popcan/join/1\",\"remote\":\"{ID}\",\"v\":3}}\n")
        );
        assert_eq!(Refusal::Busy.line(), "{\"error\":\"busy\"}\n");
        assert_eq!(json_str("a\"\\\u{1}"), "\"a\\\"\\\\\\u0001\"");
    }

    #[test]
    fn key_files() {
        let good = format!("{ID}\n");
        assert_eq!(parse_key_file(good.as_bytes()).map(|k| hex(&k)), Some(ID.to_string()));
        for bad in [
            ID.to_string(),
            format!("{ID}\n\n"),
            format!("{}\n", ID.to_uppercase()),
            format!("{ID} \n"),
            format!("{}\n", &ID[..62]),
            format!("{ID}00\n"),
            String::new(),
        ] {
            assert_eq!(parse_key_file(bad.as_bytes()), None, "{bad:?}");
        }
    }

    #[test]
    fn ticket_files() {
        assert_eq!(parse_ticket_file(b"abc-_XYZ09\n").as_deref(), Some("abc-_XYZ09"));
        let max = format!("{}\n", "a".repeat(MAX_TICKET));
        assert!(parse_ticket_file(max.as_bytes()).is_some());
        let over = format!("{}\n", "a".repeat(MAX_TICKET + 1));
        for bad in [b"abc".as_slice(), b"\n", b"abc\n\n", b"ab=c\n", b"ab c\n", b"abc\r\n", over.as_bytes()] {
            assert_eq!(parse_ticket_file(bad), None);
        }
    }

    #[test]
    fn parse_never_panics_on_prefixes() {
        let line = format!("DIAL {ID} popcan/join/1 https://relay.example.net [2001:db8::1]:7000\n");
        for i in 0..line.len() {
            let _ = parse_request(&line.as_bytes()[..i]);
            let mut b = line.clone().into_bytes();
            b[i] ^= 0x41;
            let _ = parse_request(&b);
        }
    }

    struct Rng(u64);

    impl Rng {
        fn next(&mut self) -> u64 {
            self.0 ^= self.0 << 13;
            self.0 ^= self.0 >> 7;
            self.0 ^= self.0 << 17;
            self.0
        }

        fn pick<'a>(&mut self, list: &[&'a str]) -> &'a str {
            list[(self.next() % list.len() as u64) as usize]
        }
    }

    fn reparsed(r: &Request) -> Option<String> {
        match r {
            Request::Status => Some("STATUS\n".into()),
            Request::Accept(a) => Some(format!("ACCEPT {a}\n")),
            Request::Allow(set) => {
                let items: String = set.iter().map(|a| format!(" {}", a.text())).collect();
                Some(format!("ALLOW{items}\n"))
            }
            Request::Dial(_) => None,
        }
    }

    #[test]
    fn generated_lines_never_panic_and_allow_round_trips() {
        let words = [
            "STATUS",
            "ALLOW",
            "ACCEPT",
            "DIAL",
            "popcan/join/1",
            "popcan/mesh/1",
            "popcan/mesh/1=",
            "=",
            ",",
            ID,
            "https://relay.example.net",
            "http://127.0.0.1:1",
            "192.0.2.1:7000",
            "[2001:db8::1]:7000",
            "",
            " ",
            "\u{7f}",
            "\u{e9}",
            "\0",
            "h3",
            "\r",
        ];
        let mut rng = Rng(0x9e37_79b9_7f4a_7c15);
        for _ in 0..200_000 {
            let n = rng.next() % 12;
            let mut line = String::new();
            for i in 0..n {
                if i > 0 && !rng.next().is_multiple_of(4) {
                    line.push(' ');
                }
                line.push_str(rng.pick(&words));
            }
            let mut bytes = line.into_bytes();
            if rng.next().is_multiple_of(8) && !bytes.is_empty() {
                let at = (rng.next() % bytes.len() as u64) as usize;
                bytes[at] = rng.next() as u8;
            }
            if !rng.next().is_multiple_of(16) {
                bytes.push(b'\n');
            }
            let Ok(req) = parse_request(&bytes) else { continue };
            if let Some(again) = reparsed(&req) {
                assert_eq!(parse_request(again.as_bytes()).as_ref(), Ok(&req), "{again:?}");
            }
            if let Request::Allow(set) = &req {
                assert!(set.windows(2).all(|w| w[0].alpn < w[1].alpn));
                assert!(
                    set.iter().all(|a| a.peers.len() <= MAX_ALLOWED_PEERS && a.peers.windows(2).all(|w| w[0] < w[1]))
                );
            }
        }
    }
}
