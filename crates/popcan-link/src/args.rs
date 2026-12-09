use std::net::SocketAddr;
use std::path::PathBuf;

use crate::proto::relay_url_ok;

pub const USAGE: &str =
    "usage: popcan-link --key <file> --socket <path> --bind <addr:port> --relay <url> [--relay-token <file>]

  --key <file>          endpoint Ed25519 seed: 64 lower-case hex characters and one newline, mode 0600 or stricter
  --socket <path>       control socket to create (mode 0600)
  --bind <addr:port>    UDP address for QUIC; port 0 picks one
  --relay <url>         home relay URL (https; http only for a loopback host)
  --relay-token <file>  relay ticket file (ticket and one newline), re-read when it changes
  --help                print this help
";

#[derive(Debug, PartialEq, Eq)]
pub struct Args {
    pub key: PathBuf,
    pub socket: PathBuf,
    pub bind: SocketAddr,
    pub relay: String,
    pub relay_token: Option<PathBuf>,
}

#[derive(Debug, PartialEq, Eq)]
pub enum Parsed {
    Help,
    Run(Args),
}

pub fn parse<I: IntoIterator<Item = String>>(argv: I) -> Result<Parsed, String> {
    let argv: Vec<String> = argv.into_iter().collect();
    if argv.iter().any(|a| a == "--help" || a == "-h") {
        return Ok(Parsed::Help);
    }
    let (mut key, mut socket, mut bind, mut relay, mut token) = (None, None, None, None, None);
    let mut it = argv.into_iter();
    while let Some(flag) = it.next() {
        let (name, inline) = match flag.split_once('=') {
            Some((n, v)) if n.starts_with("--") => (n.to_string(), Some(v.to_string())),
            _ => (flag.clone(), None),
        };
        let slot = match name.as_str() {
            "--key" => &mut key,
            "--socket" => &mut socket,
            "--bind" => &mut bind,
            "--relay" => &mut relay,
            "--relay-token" => &mut token,
            _ => return Err("unknown flag".into()),
        };
        let value = match inline {
            Some(v) => v,
            None => it.next().ok_or("missing value")?,
        };
        if value.is_empty() || slot.is_some() {
            return Err(format!("bad or repeated {name}"));
        }
        *slot = Some(value);
    }
    let bind: SocketAddr = bind.ok_or("--bind is required")?.parse().map_err(|_| "bad --bind")?;
    let relay = relay.ok_or("--relay is required")?;
    if !relay_url_ok(&relay) {
        return Err("bad --relay".into());
    }
    Ok(Parsed::Run(Args {
        key: key.ok_or("--key is required")?.into(),
        socket: socket.ok_or("--socket is required")?.into(),
        bind,
        relay,
        relay_token: token.map(PathBuf::from),
    }))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn v(s: &str) -> Vec<String> {
        s.split_whitespace().map(String::from).collect()
    }

    #[test]
    fn usage_names_every_flag() {
        for f in ["--key", "--socket", "--bind", "--relay", "--relay-token", "--help"] {
            assert!(USAGE.contains(f), "{f}");
        }
    }

    #[test]
    fn good() {
        let got =
            parse(v("--key k --socket s --bind 127.0.0.1:0 --relay http://127.0.0.1:3340 --relay-token t")).unwrap();
        assert_eq!(
            got,
            Parsed::Run(Args {
                key: "k".into(),
                socket: "s".into(),
                bind: "127.0.0.1:0".parse().unwrap(),
                relay: "http://127.0.0.1:3340".into(),
                relay_token: Some("t".into()),
            })
        );
        assert!(matches!(
            parse(v("--key=k --socket=s --bind=[::]:7 --relay=https://relay.example.net")),
            Ok(Parsed::Run(_))
        ));
        assert_eq!(parse(v("--bogus --help")), Ok(Parsed::Help));
    }

    #[test]
    fn bad() {
        for s in [
            "",
            "--key k --socket s --bind 127.0.0.1:0",
            "--key k --socket s --relay https://relay.example.net",
            "--key k --bind 127.0.0.1:0 --relay https://relay.example.net",
            "--socket s --bind 127.0.0.1:0 --relay https://relay.example.net",
            "--key k --socket s --bind nope --relay https://relay.example.net",
            "--key k --socket s --bind 127.0.0.1:0 --relay http://relay.example.net",
            "--key k --key k --socket s --bind 127.0.0.1:0 --relay https://relay.example.net",
            "--key k --socket s --bind 127.0.0.1:0 --relay https://relay.example.net --extra x",
            "--key k --socket s --bind 127.0.0.1:0 --relay https://relay.example.net --relay-token",
            "positional",
        ] {
            assert!(parse(v(s)).is_err(), "{s}");
        }
    }
}
