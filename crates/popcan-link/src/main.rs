mod args;
mod link;
mod proto;

use std::io::Read;
use std::os::unix::fs::{FileTypeExt, PermissionsExt};
use std::path::Path;
use std::process::ExitCode;

use tokio::net::UnixListener;
use tokio::signal::unix::{SignalKind, signal};

fn read_key(path: &Path) -> Result<[u8; 32], &'static str> {
    let f = std::fs::File::open(path).map_err(|_| "key file unreadable")?;
    let meta = f.metadata().map_err(|_| "key file unreadable")?;
    if !meta.is_file() || meta.permissions().mode() & 0o077 != 0 {
        return Err("key file must be a regular file with mode 0600 or stricter");
    }
    let mut buf = Vec::with_capacity(66);
    f.take(128).read_to_end(&mut buf).map_err(|_| "key file unreadable")?;
    proto::parse_key_file(&buf).ok_or("key file is not 64 lower-case hex characters and one newline")
}

fn prepare_socket(path: &Path) -> Result<UnixListener, &'static str> {
    match std::fs::symlink_metadata(path) {
        Ok(m) if m.file_type().is_socket() => std::fs::remove_file(path).map_err(|_| "cannot replace socket")?,
        Ok(_) => return Err("socket path holds another file"),
        Err(_) => {}
    }
    let ln = UnixListener::bind(path).map_err(|_| "cannot bind socket")?;
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600)).map_err(|_| "cannot chmod socket")?;
    Ok(ln)
}

#[tokio::main]
async fn main() -> ExitCode {
    let parsed = match args::parse(std::env::args().skip(1)) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("popcan-link: {e}\n{}", args::USAGE);
            return ExitCode::from(2);
        }
    };
    let a = match parsed {
        args::Parsed::Help => {
            print!("{}", args::USAGE);
            return ExitCode::SUCCESS;
        }
        args::Parsed::Run(a) => a,
    };
    let secret = match read_key(&a.key) {
        Ok(k) => k,
        Err(e) => {
            eprintln!("popcan-link: {e}");
            return ExitCode::from(2);
        }
    };
    let (mut term, mut int) = match (signal(SignalKind::terminate()), signal(SignalKind::interrupt())) {
        (Ok(t), Ok(i)) => (t, i),
        _ => {
            eprintln!("popcan-link: cannot install signal handlers");
            return ExitCode::from(1);
        }
    };
    let link = match link::Link::new(link::Config {
        secret,
        bind: a.bind,
        relay: a.relay,
        relay_token: a.relay_token,
        portmap: !a.bind.ip().is_loopback(),
    }) {
        Ok(l) => l,
        Err(e) => {
            eprintln!("popcan-link: {e}");
            return ExitCode::from(2);
        }
    };
    let listener = match prepare_socket(&a.socket) {
        Ok(l) => l,
        Err(e) => {
            eprintln!("popcan-link: {e}");
            return ExitCode::from(1);
        }
    };
    if let Err(e) = link.start().await {
        eprintln!("popcan-link: {e}");
        let _ = std::fs::remove_file(&a.socket);
        return ExitCode::from(1);
    }
    eprintln!("popcan-link: ready, protocol v{}", proto::VERSION);
    tokio::spawn(link.clone().serve(listener));
    tokio::select! {
        _ = term.recv() => {}
        _ = int.recv() => {}
    }
    link.shutdown().await;
    let _ = std::fs::remove_file(&a.socket);
    ExitCode::SUCCESS
}
