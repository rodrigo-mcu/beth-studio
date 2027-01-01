use crate::session::SessionEvent;
use anyhow::Context;
use smol::channel::{bounded, Sender};
#[cfg(feature = "ssh2")]
use std::path::{Path, PathBuf};

#[derive(Debug, thiserror::Error)]
#[error("host key mismatch for ssh server {remote_address}. Got fingerprint {key} instead of the expected value from your known hosts file {file:?}.")]
pub struct HostVerificationFailed {
    pub remote_address: String,
    pub key: String,
    pub file: Option<std::path::PathBuf>,
}

#[derive(Debug)]
pub struct HostVerificationEvent {
    pub message: String,
    pub(crate) reply: Sender<bool>,
}

impl HostVerificationEvent {
    pub async fn answer(self, trust_host: bool) -> anyhow::Result<()> {
        Ok(self.reply.send(trust_host).await?)
    }
    pub fn try_answer(self, trust_host: bool) -> anyhow::Result<()> {
        Ok(self.reply.try_send(trust_host)?)
    }
}

impl crate::sessioninner::SessionInner {
    #[cfg(feature = "libssh-rs")]
    pub fn host_verification_libssh(
        &mut self,
        sess: &libssh_rs::Session,
        hostname: &str,
        port: u16,
    ) -> anyhow::Result<()> {
        let key = sess
            .get_server_public_key()?
            .get_public_key_hash_hexa(libssh_rs::PublicKeyHashType::Sha256)?;

        match sess.is_known_server()? {
            libssh_rs::KnownHosts::Ok => Ok(()),
            libssh_rs::KnownHosts::NotFound | libssh_rs::KnownHosts::Unknown => {
                let (reply, confirm) = bounded(1);
                self.tx_event
                    .try_send(SessionEvent::HostVerify(HostVerificationEvent {
                        message: format!(
                            "SSH host {}:{} is not yet trusted.\n\
                                    Fingerprint: {}.\n\
                                    Trust and continue connecting?",
                            hostname, port, key
                        ),
                        reply,
                    }))
                    .context("sending HostVerify request to user")?;

                let trusted = smol::block_on(confirm.recv())
                    .context("waiting for host verification confirmation from user")?;

                if !trusted {
                    anyhow::bail!("user declined to trust host");
                }

                Ok(sess.update_known_hosts_file()?)
            }
            libssh_rs::KnownHosts::Changed => {
                let mut file = None;
                if let Some(kh) = self.config.get("userknownhostsfile") {
                    for candidate in kh.split_whitespace() {
                        file.replace(candidate.into());
                        break;
                    }
                }

                let failed = HostVerificationFailed {
                    remote_address: format!("{hostname}:{port}"),
                    key,
                    file,
                };
                self.tx_event
                    .try_send(SessionEvent::HostVerificationFailed(failed))
                    .context("sending HostVerificationFailed event to user")?;
                anyhow::bail!("Host key verification failed");
            }
            libssh_rs::KnownHosts::Other => {
                anyhow::bail!(
                    "The host key for this server was not found, but another\n\
            type of key exists. An attacker might change the default\n\
            server key to confuse your client into thinking the key\n\
            does not exist"
                );
            }
        }
    }

    /// Beth Studio (patch 0223): the known_hosts files, in order.
    #[cfg(feature = "ssh2")]
    fn known_hosts_files(&self) -> Vec<PathBuf> {
        self.config
            .get("userknownhostsfile")
            .map(|files| files.split_whitespace().map(PathBuf::from).collect())
            .unwrap_or_default()
    }

    /// Beth Studio (patch 0223): asks the server first for the key types that
    /// known_hosts already has for this host, like OpenSSH and libssh do.
    /// libssh2 always asks for ECDSA first and then reports a *changed* key
    /// when known_hosts only has, for example, the ED25519 key of the host.
    #[cfg(feature = "ssh2")]
    pub fn prefer_known_host_keys(
        &self,
        sess: &ssh2::Session,
        host: &str,
        port: u16,
    ) -> anyhow::Result<()> {
        let mut known = vec![];
        for file in self.known_hosts_files() {
            if let Ok(text) = std::fs::read(&file) {
                known.append(&mut known_key_types(
                    sess,
                    &String::from_utf8_lossy(&text),
                    host,
                    port,
                )?);
            }
        }
        sess.method_pref(ssh2::MethodType::HostKey, &host_key_preference(&known))
            .context("setting the host key algorithms")
    }

    #[cfg(feature = "ssh2")]
    pub fn host_verification(
        &mut self,
        sess: &ssh2::Session,
        remote_host_name: &str,
        port: u16,
        remote_address: &str,
    ) -> anyhow::Result<()> {
        use anyhow::anyhow;
        use base64::Engine;

        let (key, key_type) = sess
            .host_key()
            .ok_or_else(|| anyhow!("failed to get ssh host key"))?;

        let fingerprint = sess
            .host_key_hash(ssh2::HashType::Sha256)
            .map(|fingerprint| {
                let engine = base64::engine::general_purpose::STANDARD_NO_PAD;
                format!("SHA256:{}", engine.encode(fingerprint))
            })
            .ok_or_else(|| anyhow!("failed to get host fingerprint"))?;

        // Beth Studio (patch 0223): every file is looked at before deciding. A
        // host is trusted when any file has its key, and the user is asked also
        // when no known_hosts file exists yet (it used to connect unchecked).
        let files = self.known_hosts_files();
        let mut mismatch = None;
        for file in &files {
            let text = match std::fs::read(file) {
                Ok(text) => text,
                Err(err) if err.kind() == std::io::ErrorKind::NotFound => continue,
                Err(err) => {
                    return Err(err)
                        .with_context(|| format!("reading known_hosts file {}", file.display()))
                }
            };
            let known = parse_known_hosts(sess, &String::from_utf8_lossy(&text))?;
            match check_known_host(&known, remote_host_name, port, key) {
                ssh2::CheckResult::Match => return Ok(()),
                ssh2::CheckResult::NotFound => {}
                ssh2::CheckResult::Mismatch => {
                    mismatch.get_or_insert(file.clone());
                }
                ssh2::CheckResult::Failure => {
                    anyhow::bail!("failed to check the known hosts");
                }
            }
        }

        if let Some(file) = mismatch {
            let failed = HostVerificationFailed {
                remote_address: remote_address.to_string(),
                key: fingerprint,
                file: Some(file),
            };
            self.tx_event
                .try_send(SessionEvent::HostVerificationFailed(failed))
                .context("sending HostVerificationFailed event to user")?;
            anyhow::bail!("Host key verification failed");
        }

        let (reply, confirm) = bounded(1);
        self.tx_event
            .try_send(SessionEvent::HostVerify(HostVerificationEvent {
                message: format!(
                    "SSH host {} is not yet trusted.\n\
                    {:?} Fingerprint: {}.\n\
                    Trust and continue connecting?",
                    remote_address, key_type, fingerprint
                ),
                reply,
            }))
            .context("sending HostVerify request to user")?;

        let trusted = smol::block_on(confirm.recv())
            .context("waiting for host verification confirmation from user")?;

        if !trusted {
            anyhow::bail!("user declined to trust host");
        }

        if let Some(file) = files.first() {
            let line = known_hosts_line(remote_host_name, port, key)?;
            append_known_host(file, &line)
                .with_context(|| format!("writing known_hosts file {}", file.display()))?;
        }
        Ok(())
    }
}

/// Lines that libssh2 cannot parse are skipped: one of them must not make
/// every connection fail. `@cert-authority` and `@revoked` are not supported.
#[cfg(feature = "ssh2")]
fn parse_known_hosts(sess: &ssh2::Session, text: &str) -> anyhow::Result<ssh2::KnownHosts> {
    let mut known = sess.known_hosts().context("preparing known hosts")?;
    for line in text.lines().filter(|l| !l.trim_start().starts_with('@')) {
        if let Err(err) = known.read_str(line, ssh2::KnownHostFileKind::OpenSSH) {
            log::debug!("ignoring a known_hosts line: {err:#}");
        }
    }
    Ok(known)
}

/// An entry for `[host]:port` decides; without one, an entry for the plain
/// host name only counts when its key is the same (what OpenSSH does).
#[cfg(feature = "ssh2")]
fn check_known_host(
    known: &ssh2::KnownHosts,
    host: &str,
    port: u16,
    key: &[u8],
) -> ssh2::CheckResult {
    if port == 22 {
        return known.check(host, key);
    }
    match known.check(&format!("[{host}]:{port}"), key) {
        ssh2::CheckResult::NotFound => match known.check(host, key) {
            ssh2::CheckResult::Match => ssh2::CheckResult::Match,
            _ => ssh2::CheckResult::NotFound,
        },
        res => res,
    }
}

/// The key types (`ssh-ed25519`, ...) that known_hosts has for a host. libssh2
/// matches the name, so hashed host names work as well.
#[cfg(feature = "ssh2")]
fn known_key_types(
    sess: &ssh2::Session,
    text: &str,
    host: &str,
    port: u16,
) -> anyhow::Result<Vec<String>> {
    let mut types = vec![];
    for line in text.lines() {
        let Some(key_type) = line.split_whitespace().nth(1) else {
            continue;
        };
        let known = parse_known_hosts(sess, line)?;
        let listed = |name: &str| {
            // No key is equal to this one: Mismatch means "the name is there"
            matches!(known.check(name, b"?"), ssh2::CheckResult::Mismatch)
        };
        if listed(&format!("[{host}]:{port}")) || listed(host) {
            types.push(key_type.to_string());
        }
    }
    Ok(types)
}

#[cfg(feature = "ssh2")]
fn host_key_preference(known: &[String]) -> String {
    // (type in known_hosts, signature algorithms), in the order of OpenSSH
    const ALGORITHMS: &[(&str, &str)] = &[
        ("ssh-ed25519", "ssh-ed25519"),
        ("ecdsa-sha2-nistp256", "ecdsa-sha2-nistp256"),
        ("ecdsa-sha2-nistp384", "ecdsa-sha2-nistp384"),
        ("ecdsa-sha2-nistp521", "ecdsa-sha2-nistp521"),
        ("ssh-rsa", "rsa-sha2-512,rsa-sha2-256,ssh-rsa"),
    ];
    let (mut first, rest): (Vec<_>, Vec<_>) = ALGORITHMS
        .iter()
        .partition(|(key_type, _)| known.iter().any(|k| k == key_type));
    first.extend(rest);
    first
        .iter()
        .map(|(_, algorithms)| *algorithms)
        .collect::<Vec<_>>()
        .join(",")
}

#[cfg(feature = "ssh2")]
fn known_hosts_line(host: &str, port: u16, key: &[u8]) -> anyhow::Result<String> {
    use base64::Engine;
    // An SSH public key starts with the length and the name of its type
    let key_type = key
        .get(..4)
        .map(|len| u32::from_be_bytes([len[0], len[1], len[2], len[3]]) as usize)
        .and_then(|len| key.get(4..)?.get(..len))
        .and_then(|name| std::str::from_utf8(name).ok())
        .context("the host key has no type")?;
    let host = if port == 22 {
        host.to_string()
    } else {
        format!("[{host}]:{port}")
    };
    let key = base64::engine::general_purpose::STANDARD.encode(key);
    Ok(format!("{host} {key_type} {key}\n"))
}

/// Adds a line and leaves the rest of the file alone. (libssh2 would write the
/// whole file again, without the comments and the lines it does not know.)
#[cfg(feature = "ssh2")]
fn append_known_host(file: &Path, line: &str) -> std::io::Result<()> {
    use std::io::Write;
    if let Some(dir) = file.parent() {
        std::fs::create_dir_all(dir)?;
    }
    let unfinished = std::fs::read(file)
        .map(|text| !text.is_empty() && !text.ends_with(b"\n"))
        .unwrap_or(false);
    let mut out = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(file)?;
    let newline = if unfinished { "\n" } else { "" };
    out.write_all(format!("{newline}{line}").as_bytes())
}

#[cfg(all(test, feature = "ssh2"))]
mod test {
    use super::*;

    /// Not a real key: the type, and bytes that tell one key from another.
    fn key(key_type: &str, fill: u8) -> Vec<u8> {
        let mut key = (key_type.len() as u32).to_be_bytes().to_vec();
        key.extend(key_type.as_bytes());
        key.extend([0, 0, 0, 32]);
        key.extend([fill; 32]);
        key
    }

    fn outcome(text: &str, host: &str, port: u16, key: &[u8]) -> String {
        let sess = ssh2::Session::new().unwrap();
        let known = parse_known_hosts(&sess, text).unwrap();
        format!("{:?}", check_known_host(&known, host, port, key))
    }

    #[test]
    fn written_line_is_recognized() {
        let ed = key("ssh-ed25519", 1);
        for port in [22, 2222] {
            let line = known_hosts_line("srv", port, &ed).unwrap();
            assert_eq!(outcome(&line, "srv", port, &ed), "Match");
            assert_eq!(outcome(&line, "other", port, &ed), "NotFound");
            let changed = key("ssh-ed25519", 2);
            assert_eq!(outcome(&line, "srv", port, &changed), "Mismatch");
        }
    }

    #[test]
    fn another_port_of_the_same_host() {
        let ed = key("ssh-ed25519", 1);
        let line = known_hosts_line("srv", 22, &ed).unwrap();
        assert_eq!(outcome(&line, "srv", 2222, &ed), "Match");
        // a container on another port has its own key: ask, do not refuse
        let other = key("ssh-ed25519", 2);
        assert_eq!(outcome(&line, "srv", 2222, &other), "NotFound");
    }

    #[test]
    fn unsupported_lines_do_not_break_the_file() {
        let ed = key("ssh-ed25519", 1);
        let text = format!(
            "# comment\n\n@cert-authority *.x ssh-rsa AAAA\nbroken\n{}",
            known_hosts_line("srv", 22, &ed).unwrap()
        );
        assert_eq!(outcome(&text, "srv", 22, &ed), "Match");
    }

    #[test]
    fn known_key_type_is_asked_first() {
        let sess = ssh2::Session::new().unwrap();
        let text = format!(
            "{}{}",
            known_hosts_line("srv", 22, &key("ssh-rsa", 1)).unwrap(),
            known_hosts_line("other", 22, &key("ecdsa-sha2-nistp256", 1)).unwrap(),
        );
        let known = known_key_types(&sess, &text, "srv", 22).unwrap();
        assert_eq!(known, ["ssh-rsa"]);
        assert!(host_key_preference(&known).starts_with("rsa-sha2-512,rsa-sha2-256,ssh-rsa,"));
        assert!(host_key_preference(&[]).starts_with("ssh-ed25519,ecdsa-"));
        sess.method_pref(ssh2::MethodType::HostKey, &host_key_preference(&known))
            .unwrap();
    }

    #[test]
    fn append_keeps_the_rest_of_the_file() {
        let dir = assert_fs::TempDir::new().unwrap();
        let file = dir.path().join("new").join("known_hosts");
        append_known_host(&file, "a t k\n").unwrap();
        std::fs::write(&file, "# mine\nb t k").unwrap();
        append_known_host(&file, "a t k\n").unwrap();
        assert_eq!(
            std::fs::read_to_string(&file).unwrap(),
            "# mine\nb t k\na t k\n"
        );
    }
}
