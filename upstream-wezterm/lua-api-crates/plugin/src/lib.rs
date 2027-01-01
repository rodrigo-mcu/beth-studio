use anyhow::{anyhow, Context};
use config::lua::get_or_create_sub_module;
use config::lua::mlua::{self, Lua, Value};
use luahelper::to_lua;
use std::path::{Path, PathBuf};
use tempfile::TempDir;
use wezterm_dynamic::{FromDynamic, ToDynamic};

mod git;

#[derive(FromDynamic, ToDynamic, Debug)]
struct RepoSpec {
    url: String,
    component: String,
    plugin_dir: PathBuf,
}

/// Given a URL, generate a string that can be used as a directory name.
/// The returned name must be a single valid filesystem component
fn compute_repo_dir(url: &str) -> String {
    let mut dir = String::new();
    for c in url.chars() {
        match c {
            '/' | '\\' => {
                dir.push_str("sZs");
            }
            ':' => {
                dir.push_str("sCs");
            }
            '.' => {
                dir.push_str("sDs");
            }
            '-' | '_' => dir.push(c),
            c if c.is_alphanumeric() => dir.push(c),
            c => dir.push_str(&format!("u{}", c as u32)),
        }
    }
    if dir.ends_with("sZs") {
        dir.truncate(dir.len() - 3);
    }
    dir
}

/// The first remote of a clone, and its URL
fn get_remote(path: &Path) -> anyhow::Result<(String, String)> {
    let remotes = git::local(path, &["remote"])?;
    let name = remotes
        .lines()
        .next()
        .ok_or_else(|| anyhow!("no remotes!?"))?
        .to_string();
    let url = git::local(path, &["config", "--get", &format!("remote.{name}.url")])?;
    Ok((name, url))
}

impl RepoSpec {
    fn parse(url: String) -> anyhow::Result<Self> {
        let component = compute_repo_dir(&url);
        if component.starts_with('.') {
            anyhow::bail!("invalid repo spec {url}");
        }

        let plugin_dir = RepoSpec::plugins_dir().join(&component);

        Ok(Self {
            url,
            component,
            plugin_dir,
        })
    }

    fn load_from_dir(path: PathBuf) -> anyhow::Result<Self> {
        let component = path
            .file_name()
            .ok_or_else(|| anyhow!("missing file name!?"))?
            .to_str()
            .ok_or_else(|| anyhow!("{path:?} isn't unicode"))?
            .to_string();

        let plugin_dir = RepoSpec::plugins_dir().join(&component);

        let (_, url) = get_remote(&path)
            .with_context(|| format!("Unable to create a complete RepoSpec for repo at {path:?}"))?;
        Ok(Self {
            component,
            url,
            plugin_dir,
        })
    }

    fn plugins_dir() -> PathBuf {
        config::DATA_DIR.join("plugins")
    }

    fn checkout_path(&self) -> PathBuf {
        Self::plugins_dir().join(&self.component)
    }

    fn is_checked_out(&self) -> bool {
        self.checkout_path().exists()
    }

    fn update(&self) -> anyhow::Result<()> {
        self.update_at(&self.checkout_path())
    }

    fn update_at(&self, path: &Path) -> anyhow::Result<()> {
        let (remote, url) = get_remote(path)?;
        // The HEAD of the remote is its default branch
        git::fetch(path, &remote, &url).context("fetch")?;

        if git::is_ancestor(path, "FETCH_HEAD", "HEAD")? {
            log::debug!("{} is up to date!", self.component);
            return Ok(());
        }
        if git::is_ancestor(path, "HEAD", "FETCH_HEAD")? {
            log::debug!("{} can fast forward!", self.component);
            git::local(path, &["reset", "--hard", "--quiet", "FETCH_HEAD"])
                .context("fast forward")?;
            return Ok(());
        }

        log::debug!("{} will merge", self.component);
        if let Err(err) = git::local(path, &["merge", "--no-edit", "--quiet", "FETCH_HEAD"]) {
            // Do not leave a half merged plugin behind
            git::local(path, &["merge", "--abort"]).ok();
            return Err(err).context("merge");
        }
        Ok(())
    }

    fn check_out(&self) -> anyhow::Result<()> {
        let plugins_dir = Self::plugins_dir();
        std::fs::create_dir_all(&plugins_dir)?;
        let target_dir = TempDir::new_in(&plugins_dir)?;
        log::debug!("Cloning {} into temporary dir {target_dir:?}", self.url);
        git::clone(&self.url, target_dir.path())?;
        let target_dir = target_dir.keep();
        let checkout_path = self.checkout_path();
        match std::fs::rename(&target_dir, &checkout_path) {
            Ok(_) => {
                log::info!("Cloned {} into {checkout_path:?}", self.url);
                Ok(())
            }
            Err(err) => {
                log::error!(
                    "Failed to rename {target_dir:?} -> {:?}, removing temporary dir",
                    self.checkout_path()
                );
                if let Err(err) = std::fs::remove_dir_all(&target_dir) {
                    log::error!(
                        "Failed to remove {target_dir:?}: {err:#}, \
                         you will need to remove it manually"
                    );
                }
                Err(err.into())
            }
        }
    }
}

fn require_plugin(lua: &Lua, url: String) -> anyhow::Result<Value<'_>> {
    let spec = RepoSpec::parse(url)?;

    if !spec.is_checked_out() {
        spec.check_out()?;
    }

    let require: mlua::Function = lua.globals().get("require")?;
    match require.call::<_, Value>(spec.component.to_string()) {
        Ok(value) => Ok(value),
        Err(err) => {
            log::error!(
                "Failed to require {} which is stored in {:?}: {err:#}",
                spec.component,
                spec.checkout_path()
            );
            Err(err.into())
        }
    }
}

fn list_plugins() -> anyhow::Result<Vec<RepoSpec>> {
    let mut plugins = vec![];

    let plugins_dir = RepoSpec::plugins_dir();
    std::fs::create_dir_all(&plugins_dir)?;

    for entry in plugins_dir.read_dir()? {
        let entry = entry?;
        // A name with a leading dot is the temporary dir of an interrupted clone
        if entry.path().is_dir() && !entry.file_name().to_string_lossy().starts_with('.') {
            plugins.push(RepoSpec::load_from_dir(entry.path())?);
        }
    }

    Ok(plugins)
}

pub fn register(lua: &Lua) -> anyhow::Result<()> {
    let plugin_mod = get_or_create_sub_module(lua, "plugin")?;
    plugin_mod.set(
        "require",
        lua.create_function(|lua: &Lua, repo_spec: String| {
            require_plugin(lua, repo_spec).map_err(|e| mlua::Error::external(format!("{e:#}")))
        })?,
    )?;

    plugin_mod.set(
        "list",
        lua.create_function(|lua, _: ()| {
            let plugins = list_plugins().map_err(|e| mlua::Error::external(format!("{e:#}")))?;
            to_lua(lua, plugins)
        })?,
    )?;

    plugin_mod.set(
        "update_all",
        lua.create_function(|_, _: ()| {
            let plugins = list_plugins().map_err(|e| mlua::Error::external(format!("{e:#}")))?;
            for p in plugins {
                match p.update() {
                    Ok(_) => log::info!("Updated {p:?}"),
                    Err(err) => log::error!("Failed to update {p:?}: {err:#}"),
                }
            }
            Ok(())
        })?,
    )?;
    Ok(())
}

#[cfg(test)]
mod test {
    use super::*;

    fn run(dir: &Path, args: &[&str]) {
        let status = std::process::Command::new("git")
            .current_dir(dir)
            .args(["-c", "user.name=t", "-c", "user.email=t@example.invalid"])
            .args(["-c", "commit.gpgsign=false"])
            .args(args)
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
            .unwrap();
        assert!(status.success(), "git {args:?}");
    }

    fn commit(repo: &Path, file: &str, text: &str) {
        std::fs::write(repo.join(file), text).unwrap();
        run(repo, &["add", "."]);
        run(repo, &["commit", "-m", "x"]);
    }

    fn read(path: PathBuf) -> String {
        std::fs::read_to_string(path).unwrap().trim().to_string()
    }

    /// The whole life of a plugin, with a repository on the disk. One test,
    /// because the data dir is a global.
    #[test]
    fn require_list_and_update() {
        let tmp = TempDir::new().unwrap();
        let source = tmp.path().join("com espaço & ção");
        std::fs::create_dir(&source).unwrap();
        run(&source, &["init", "-b", "principal", "."]);
        commit(&source, "init.lua", "um");

        let dir = tmp.path().join("plugins");
        std::fs::create_dir(&dir).unwrap();
        let url = source.to_str().unwrap().to_string();
        let plugin = RepoSpec {
            url: url.clone(),
            component: "p".to_string(),
            plugin_dir: dir.join("p"),
        };
        git::clone(&plugin.url, &plugin.plugin_dir).unwrap();
        assert_eq!(read(dir.join("p/init.lua")), "um");
        assert_eq!(
            get_remote(&plugin.plugin_dir).unwrap(),
            ("origin".to_string(), url)
        );

        // nothing new
        plugin.update_at(&plugin.plugin_dir).unwrap();
        // fast forward, over a local change in the same file
        commit(&source, "init.lua", "dois");
        std::fs::write(dir.join("p/init.lua"), "mexido").unwrap();
        plugin.update_at(&plugin.plugin_dir).unwrap();
        assert_eq!(read(dir.join("p/init.lua")), "dois");
        // both sides changed: merge
        run(&plugin.plugin_dir, &["config", "user.name", "t"]);
        run(&plugin.plugin_dir, &["config", "user.email", "t@example.invalid"]);
        run(&plugin.plugin_dir, &["config", "commit.gpgsign", "false"]);
        commit(&plugin.plugin_dir, "local.lua", "meu");
        commit(&source, "novo.lua", "tres");
        plugin.update_at(&plugin.plugin_dir).unwrap();
        assert_eq!(read(dir.join("p/local.lua")), "meu");
        assert_eq!(read(dir.join("p/novo.lua")), "tres");
        // conflict: an error, and the plugin stays as it was
        commit(&plugin.plugin_dir, "init.lua", "meu");
        commit(&source, "init.lua", "deles");
        assert!(plugin.update_at(&plugin.plugin_dir).is_err());
        assert_eq!(read(dir.join("p/init.lua")), "meu");

        // a dir that is not a clone is an error, even inside another repository
        let plain = source.join("solto");
        std::fs::create_dir(&plain).unwrap();
        assert!(get_remote(&plain).is_err());
    }

    #[test]
    fn test_compute_repo_dir() {
        for (input, expect) in &[
            ("foo", "foo"),
            (
                "githubsDscom/wezterm/wezterm-plugins",
                "githubsDscomsZsweztermsZswezterm-plugins",
            ),
            ("localhost:8080/repo", "localhostsCs8080sZsrepo"),
        ] {
            let result = compute_repo_dir(input);
            assert_eq!(&result, expect, "for input {input}");
        }
    }
}
