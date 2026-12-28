#![forbid(unsafe_code)]

mod c4;
mod model;
mod view;

use model::{ConsoleState, Tab, demo_snapshot, empty_snapshot, error_snapshot};
use rune::AppSpec;

fn init() -> ConsoleState {
    let mut state = ConsoleState::default();
    if std::env::var_os("C4_CONSOLE_DEMO").is_some() {
        state.apply_snapshot(demo_snapshot());
        return state;
    }
    if rune::is_headless() {
        state.apply_snapshot(demo_snapshot());
        return state;
    }
    let bin = c4::resolve_c4_bin();
    state.apply_snapshot(c4::fetch_snapshot(&bin));
    state
}

fn apply_demo(s: &mut ConsoleState, tab: Tab) {
    s.apply_snapshot(demo_snapshot());
    s.tab = tab;
}

fn scene_overview(s: &mut ConsoleState) {
    apply_demo(s, Tab::Overview);
}

fn scene_listeners(s: &mut ConsoleState) {
    apply_demo(s, Tab::Listeners);
}

fn scene_callbacks(s: &mut ConsoleState) {
    apply_demo(s, Tab::Callbacks);
}

fn scene_payloads(s: &mut ConsoleState) {
    apply_demo(s, Tab::Payloads);
}

fn scene_logs(s: &mut ConsoleState) {
    apply_demo(s, Tab::Logs);
}

fn scene_empty(s: &mut ConsoleState) {
    s.apply_snapshot(empty_snapshot());
    s.tab = Tab::Overview;
}

fn scene_error(s: &mut ConsoleState) {
    s.apply_snapshot(error_snapshot());
    s.tab = Tab::Logs;
}

fn main() {
    rune::run(AppSpec::<ConsoleState> {
        scenes: &[
            ("overview", scene_overview),
            ("listeners", scene_listeners),
            ("callbacks", scene_callbacks),
            ("payloads", scene_payloads),
            ("logs", scene_logs),
            ("empty", scene_empty),
            ("error", scene_error),
        ],
        ..AppSpec::new("C4 Console", (1120.0, 720.0), init, view::view)
    });
}

#[cfg(test)]
mod tests {
    use super::*;
    use model::{InstanceStatus, LogLevel, parse_envelope, sanitize};
    use rune::{Env, Runtime};

    #[test]
    fn switching_tabs_updates_state_and_renders() {
        let env = Env {
            system_dark: true,
            scale: 1.0,
        };
        let mut s = ConsoleState::default();
        s.apply_snapshot(demo_snapshot());
        let mut rt = Runtime::new(s, view::view, (1120.0, 720.0), env);
        rt.frame(0.0);
        assert_eq!(rt.state.tab, Tab::Overview);

        for (key, expected) in [
            ("tab-listeners", Tab::Listeners),
            ("tab-callbacks", Tab::Callbacks),
            ("tab-payloads", Tab::Payloads),
            ("tab-logs", Tab::Logs),
            ("tab-overview", Tab::Overview),
        ] {
            let (x, y) = rt.find(key).expect("tab element must be laid out");
            rt.pointer_down(x, y);
            rt.pointer_up(x, y);
            rt.frame(1.0 / 60.0);
            assert_eq!(rt.state.tab, expected, "clicking {key} selects {expected:?}");
        }
    }

    #[test]
    fn parse_envelope_validates_schema_and_command() {
        let ok = r#"{
            "schema_version": "v1",
            "command": "status",
            "timestamp": "2026-12-28T18:00:00Z",
            "data": [{
                "name": "mythic",
                "type": "Mythic",
                "status": "Running",
                "provider_kind": "native",
                "capabilities": ["lifecycle", "status"]
            }]
        }"#;
        let parsed = parse_envelope::<Vec<InstanceStatus>>(ok, "status").unwrap();
        assert_eq!(parsed.data.len(), 1);
        assert_eq!(parsed.data[0].name, "mythic");

        let bad_ver = ok.replace("\"v1\"", "\"v2\"");
        let err = parse_envelope::<Vec<InstanceStatus>>(&bad_ver, "status").unwrap_err();
        assert!(err.contains("schema_version"), "got: {err}");

        let bad_cmd = ok.replace("\"command\": \"status\"", "\"command\": \"detect\"");
        let err = parse_envelope::<Vec<InstanceStatus>>(&bad_cmd, "status").unwrap_err();
        assert!(err.contains("command"), "got: {err}");

        let null_data = r#"{"schema_version":"v1","command":"status","timestamp":"2026-12-28T18:00:00Z","data":null}"#;
        assert!(parse_envelope::<Vec<InstanceStatus>>(null_data, "status").is_err());
    }

    #[test]
    fn sanitize_strips_control_characters() {
        let dirty = "mythic\u{001b}[31m\n\r\t";
        assert_eq!(sanitize(dirty), "mythic[31m");
    }

    #[cfg(unix)]
    #[test]
    fn fetch_snapshot_consumes_fake_c4_cli_and_keeps_stderr_separate() {
        use std::fs;
        use std::os::unix::fs::PermissionsExt;

        let dir = std::env::temp_dir().join(format!("c4-console-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let script = dir.join("c4");
        fs::write(
            &script,
            r#"#!/bin/sh
case "$1 $2" in
  "status -o")
    cat <<'EOF'
{"schema_version":"v1","command":"status","timestamp":"2026-12-28T18:00:00Z","data":[{"name":"mythic","type":"Mythic","status":"Running","host":"127.0.0.1:7443","version":"3.3.1","message":"ok\u0007","provider_kind":"native","capabilities":["lifecycle","status"]}]}
EOF
    ;;
  "detect -o")
    printf '{"schema_version":"v1","command":"detect","timestamp":"2026-12-28T18:00:00Z","data":[]}\n'
    ;;
  "listener list")
    printf 'hasura_secret not configured\n' >&2
    exit 1
    ;;
  "callback list")
    printf '{"schema_version":"v1","command":"callback list","timestamp":"2026-12-28T18:00:00Z","data":[]}\n'
    ;;
  "payload list")
    printf '{"schema_version":"v1","command":"payload list","timestamp":"2026-12-28T18:00:00Z","data":[]}\n'
    ;;
  *)
    printf 'unexpected args: %s\n' "$*" >&2
    exit 2
    ;;
esac
"#,
        )
        .unwrap();
        let mut perms = fs::metadata(&script).unwrap().permissions();
        perms.set_mode(0o755);
        fs::set_permissions(&script, perms).unwrap();

        let snap = c4::fetch_snapshot(&script);
        let _ = fs::remove_dir_all(&dir);

        assert!(snap.has_error);
        assert_eq!(snap.instances.len(), 1);
        assert_eq!(snap.instances[0].message, "ok");
        assert!(snap.listeners.is_empty());
        assert!(snap.logs.iter().any(|l| {
            l.level == LogLevel::Error
                && l.source == "c4 listener list -o json"
                && l.message.contains("hasura_secret not configured")
        }));
    }
}
