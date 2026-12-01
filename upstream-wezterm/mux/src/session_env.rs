//! Beth Studio (patch 0218): marks that say which agent or Studio session a
//! process belongs to. They come along when `bethstudio.exe cli spawn`, or the
//! host itself, is started from inside Claude Code, and a terminal that has
//! them passes for a part of a session that is not its own (a Claude opened
//! there takes itself for a child of the other, hooks and the bridge between
//! agents answer with the wrong identity, the messaging token leaks).
//!
//! Only marks of a session are here. What a person sets to configure Claude
//! (`ANTHROPIC_*`, `CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_USE_BEDROCK`,
//! `CLAUDE_CODE_DISABLE_MOUSE`, `CLAUDE_EFFORT`, ...) stays. On Windows a name
//! saved for the user or the machine also stays: `CommandBuilder` takes those
//! from the registry.

use portable_pty::CommandBuilder;

const MARKS: &[&str] = &[
    // Claude Code, set for what it starts.
    "CLAUDECODE",
    "CLAUDE_PID",
    "CLAUDE_CODE_SESSION_ID",
    "CLAUDE_CODE_CHILD_SESSION",
    "CLAUDE_CODE_CHILD_NOTES_DIR",
    "CLAUDE_CODE_SESSION_ATTENDED",
    "CLAUDE_CODE_MESSAGING_SOCKET",
    "CLAUDE_CODE_MESSAGING_TOKEN",
    "CLAUDE_CODE_ENTRYPOINT",
    "CLAUDE_CODE_EXECPATH",
    // The Studio: its session, the name an agent took in the bridge, and the
    // address and key a window of a single terminal gets.
    "BETHSTUDIO_SESSION",
    "BETHSTUDIO_PONTE_NOME",
    "BETHSTUDIO_TERM_URL",
    "BETHSTUDIO_TERM_API",
    "BETHSTUDIO_TERM_TOKEN",
];

/// For this process and all it starts. Call before there are other threads.
pub fn drop_from_process() {
    for name in MARKS {
        std::env::remove_var(name);
    }
}

/// For a command a client sent, with the environment of the client. A name
/// this machine has saved (registry) is one the person wants.
pub fn drop_from_command(cmd: &mut CommandBuilder) {
    let present: Vec<_> = MARKS
        .iter()
        .filter(|name| cmd.get_env(name).is_some())
        .collect();
    if present.is_empty() {
        return;
    }
    let own = CommandBuilder::new_default_prog();
    for name in present {
        if own.get_env(name) != cmd.get_env(name) {
            cmd.env_remove(name);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn marks_go_and_configuration_stays() {
        let kept = [
            "ANTHROPIC_API_KEY",
            "CLAUDE_CONFIG_DIR",
            "CLAUDE_CODE_USE_BEDROCK",
            "CLAUDE_CODE_MAX_OUTPUT_TOKENS",
            "CLAUDE_CODE_DISABLE_MOUSE",
            "CLAUDE_EFFORT",
            "BETHSTUDIO_HOST_ID",
            "BETHSTUDIO_DATA_DIR",
            "WEZTERM_UNIX_SOCKET",
        ];
        let mut cmd = CommandBuilder::new("dummy");
        for name in kept.iter().chain(MARKS) {
            cmd.env(name, "from-another-session");
        }
        drop_from_command(&mut cmd);
        for name in MARKS {
            assert!(cmd.get_env(name).is_none(), "{name}");
        }
        for name in kept {
            assert_eq!(cmd.get_env(name).unwrap(), "from-another-session", "{name}");
        }
    }

    #[test]
    fn a_command_without_marks_is_left_alone() {
        let mut cmd = CommandBuilder::new("dummy");
        for name in MARKS {
            cmd.env_remove(name);
        }
        let before = cmd.clone();
        drop_from_command(&mut cmd);
        assert_eq!(cmd, before);
    }
}
