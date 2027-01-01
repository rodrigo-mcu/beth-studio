/// The output of a git command; empty when it fails
fn git(args: &[&str]) -> String {
    match std::process::Command::new("git").args(args).output() {
        Ok(out) if out.status.success() => String::from_utf8_lossy(&out.stdout).trim().to_string(),
        _ => String::new(),
    }
}

fn main() {
    println!("cargo:rerun-if-changed=build.rs");

    // If a file named `.tag` is present, we'll take its contents for the
    // version number that we report in wezterm -h.
    let mut ci_tag = String::new();
    if let Ok(tag) = std::fs::read("../.tag") {
        if let Ok(s) = String::from_utf8(tag) {
            ci_tag = s.trim().to_string();
            println!("cargo:rerun-if-changed=../.tag");
        }
    } else {
        // Otherwise we'll derive it from the git information

        // Beth Studio (patch 0224): only the git program, without libgit2
        let branch = git(&["symbolic-ref", "--quiet", "HEAD"]);
        if !branch.is_empty() {
            let path = git(&["rev-parse", "--git-path", &branch]);
            if let Ok(path) = std::path::Path::new(&path).canonicalize() {
                println!("cargo:rerun-if-changed={}", path.display());
            }
        }

        ci_tag = git(&[
            "-c",
            "core.abbrev=8",
            "show",
            "-s",
            "--format=%cd-%h",
            "--date=format:%Y%m%d-%H%M%S",
        ]);
    }

    let target = std::env::var("TARGET").unwrap_or_else(|_| "unknown".to_string());

    println!("cargo:rustc-env=WEZTERM_TARGET_TRIPLE={}", target);
    println!("cargo:rustc-env=WEZTERM_CI_TAG={}", ci_tag);
}
