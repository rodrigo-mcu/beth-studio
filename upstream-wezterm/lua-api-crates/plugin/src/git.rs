//! Beth Studio (patch 0224): runs the installed `git` program.
//!
//! libgit2 is not used because it carries xdiff (LGPL-2.1), which would be
//! linked statically into our programs.
//!
//! The arguments never go through a shell, git never asks anything, and only
//! the transports that libgit2 had here (https, http, git, local path) work.
use anyhow::{anyhow, bail, Context};
use std::ffi::OsStr;
use std::io::{Read, Seek, SeekFrom};
use std::path::Path;
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

/// Loading the config waits for this, so it cannot be forever
const NETWORK_TIMEOUT: Duration = Duration::from_secs(300);
const LOCAL_TIMEOUT: Duration = Duration::from_secs(60);

/// Variables of a git that may have started us: they would point the
/// commands to another repository
const INHERITED: &[&str] = &[
    "GIT_DIR",
    "GIT_WORK_TREE",
    "GIT_INDEX_FILE",
    "GIT_OBJECT_DIRECTORY",
    "GIT_ALTERNATE_OBJECT_DIRECTORIES",
    "GIT_COMMON_DIR",
    "GIT_NAMESPACE",
    "GIT_PREFIX",
    "GIT_CONFIG_PARAMETERS",
    "GIT_CONFIG_COUNT",
];

pub fn clone(url: &str, dest: &Path) -> anyhow::Result<()> {
    let protocols = allowed_protocols(url)?;
    let args: &[&OsStr] = &[
        "clone".as_ref(),
        "--quiet".as_ref(),
        "--recurse-submodules".as_ref(),
        "--".as_ref(),
        url.as_ref(),
        dest.as_ref(),
    ];
    check(run("git", None, protocols, args, NETWORK_TIMEOUT)?).map(|_| ())
}

/// Leaves the default branch of the remote in FETCH_HEAD
pub fn fetch(repo: &Path, remote: &str, url: &str) -> anyhow::Result<()> {
    let protocols = allowed_protocols(url)?;
    let args = ["fetch", "--quiet", "--no-recurse-submodules", "--", remote, "HEAD"];
    let args: Vec<&OsStr> = args.iter().map(OsStr::new).collect();
    check(run("git", Some(repo), protocols, &args, NETWORK_TIMEOUT)?).map(|_| ())
}

/// A command that does not use the network
pub fn local(repo: &Path, args: &[&str]) -> anyhow::Result<String> {
    check(run_local(repo, args)?)
}

pub fn is_ancestor(repo: &Path, older: &str, newer: &str) -> anyhow::Result<bool> {
    let out = run_local(repo, &["merge-base", "--is-ancestor", older, newer])?;
    match out.code {
        Some(0) => Ok(true),
        Some(1) => Ok(false),
        _ => check(out).map(|_| false),
    }
}

fn run_local(repo: &Path, args: &[&str]) -> anyhow::Result<Output> {
    let args: Vec<&OsStr> = args.iter().map(OsStr::new).collect();
    run("git", Some(repo), "", &args, LOCAL_TIMEOUT)
}

/// Checks the address and returns the value of GIT_ALLOW_PROTOCOL, which git
/// also applies to redirects, submodules and `url.*.insteadOf`.
fn allowed_protocols(url: &str) -> anyhow::Result<&'static str> {
    if url.is_empty() || url.starts_with('-') || url.chars().any(char::is_control) {
        bail!("invalid plugin address {url:?}");
    }
    // `ext::command` and the like run a program of git-remote-*
    if let Some((helper, _)) = url.split_once("::") {
        if helper
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || "+-._".contains(c))
        {
            bail!("plugin address {url:?} uses a transport that is not allowed");
        }
    }
    match url.split_once("://") {
        // A repository on the disk; submodules of a remote one cannot be
        None => Ok("file:git:http:https"),
        Some((scheme, _)) => match scheme.to_ascii_lowercase().as_str() {
            "file" => Ok("file:git:http:https"),
            "http" | "https" | "git" => Ok("git:http:https"),
            _ => bail!(
                "plugin address {url:?} uses a transport that is not allowed; \
                 use https, http, git or a local path"
            ),
        },
    }
}

struct Output {
    command: String,
    code: Option<i32>,
    stdout: String,
    stderr: String,
}

fn check(out: Output) -> anyhow::Result<String> {
    if out.code == Some(0) {
        return Ok(out.stdout.trim_end().to_string());
    }
    let reason = out.stderr.trim();
    bail!(
        "git {} failed: {}",
        out.command,
        if reason.is_empty() { "no message" } else { reason }
    )
}

fn run(
    program: &str,
    repo: Option<&Path>,
    protocols: &str,
    args: &[&OsStr],
    timeout: Duration,
) -> anyhow::Result<Output> {
    let command = args[0].to_string_lossy().to_string();
    let mut cmd = Command::new(program);
    for name in INHERITED {
        cmd.env_remove(name);
    }
    cmd.env("GIT_ALLOW_PROTOCOL", protocols)
        // Without a terminal or a window to ask for a password
        .env("GIT_TERMINAL_PROMPT", "0")
        .env("GCM_INTERACTIVE", "never")
        .env("GIT_ASKPASS", "")
        .env("SSH_ASKPASS", "")
        .args(["-c", "core.askPass="])
        // Gives up on a connection that stalls
        .args(["-c", "http.lowSpeedLimit=100", "-c", "http.lowSpeedTime=30"]);
    if let Some(repo) = repo {
        // A dir that is not a clone must not act on a repository above it
        if let Some(parent) = repo.parent() {
            cmd.env("GIT_CEILING_DIRECTORIES", parent);
        }
        cmd.current_dir(repo);
    }
    cmd.args(args);
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }

    // Files and not pipes: a helper of git that outlives it cannot hold us
    let mut stdout = tempfile::tempfile()?;
    let mut stderr = tempfile::tempfile()?;
    let mut child = cmd
        .stdin(Stdio::null())
        .stdout(stdout.try_clone()?)
        .stderr(stderr.try_clone()?)
        .spawn()
        .map_err(|err| match err.kind() {
            std::io::ErrorKind::NotFound => anyhow!(
                "plugins need the git program, which was not found. \
                 Install it (https://git-scm.com) and make sure that it is in the PATH"
            ),
            _ => anyhow!(err).context("running git"),
        })?;

    let start = Instant::now();
    let status = loop {
        if let Some(status) = child.try_wait().context("waiting for git")? {
            break status;
        }
        if start.elapsed() >= timeout {
            child.kill().ok();
            child.wait().ok();
            bail!("git {command} took more than {} s", timeout.as_secs());
        }
        std::thread::sleep(Duration::from_millis(20));
    };

    let mut read = |file: &mut std::fs::File| -> anyhow::Result<String> {
        let mut text = vec![];
        file.seek(SeekFrom::Start(0))?;
        file.read_to_end(&mut text)?;
        Ok(String::from_utf8_lossy(&text).to_string())
    };
    Ok(Output {
        command,
        code: status.code(),
        stdout: read(&mut stdout)?,
        stderr: read(&mut stderr)?,
    })
}

#[cfg(test)]
mod test {
    use super::*;

    #[test]
    fn addresses() {
        for url in [
            "",
            "-uxyz",
            "--upload-pack=touch x",
            "ext::sh -c touch% x",
            "fd::17",
            "https::https://example.com/x",
            "ssh://host/x",
            "EXT://x",
            "https://host/a\nb",
        ] {
            assert!(allowed_protocols(url).is_err(), "{url:?}");
        }
        let remote = "git:http:https";
        for url in ["https://github.com/a/b", "HTTP://h/b", "git://h/b"] {
            assert_eq!(allowed_protocols(url).unwrap(), remote, "{url:?}");
        }
        for url in ["file:///tmp/x", "/tmp/x", "C:\\x\\y", "/tmp/a b::c"] {
            assert!(allowed_protocols(url).unwrap().starts_with("file:"), "{url:?}");
        }
    }

    #[test]
    fn ssh_shorthand_is_refused_by_git() {
        let tmp = tempfile::tempdir().unwrap();
        let err = clone("git@example.invalid:a/b", &tmp.path().join("x")).unwrap_err();
        assert!(format!("{err:#}").contains("not allowed"), "{err:#}");
    }

    #[test]
    fn missing_git_is_explained() {
        let err = run(
            "git-that-does-not-exist",
            None,
            "",
            &["version".as_ref()],
            LOCAL_TIMEOUT,
        )
        .err()
        .unwrap();
        assert!(format!("{err:#}").contains("need the git program"), "{err:#}");
    }

    #[test]
    fn gives_up_at_the_deadline() {
        // a server that accepts and never answers
        let server = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!("http://{}/x", server.local_addr().unwrap());
        let start = Instant::now();
        let err = run(
            "git",
            None,
            "http",
            &["ls-remote".as_ref(), "--".as_ref(), url.as_ref()],
            Duration::from_secs(2),
        )
        .err()
        .unwrap();
        assert!(format!("{err:#}").contains("took more than"), "{err:#}");
        assert!(start.elapsed() < Duration::from_secs(20));
    }
}
