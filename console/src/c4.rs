//! Subprocess adapter consuming C4's `v1` `-o json` stdout contract.
//!
//! C4 Console never reads `c4.toml`, `*_FILE` secrets, Docker sockets, or C2 APIs directly.
//! All data and credential precedence stay behind the `c4` CLI boundary.

use std::path::{Path, PathBuf};
use std::process::Command;

use serde::de::DeserializeOwned;

use crate::model::{
    Callback, ConsoleSnapshot, DataMode, DetectionResult, EXPECTED_SCHEMA_VERSION, InstanceStatus,
    Listener, LogEntry, LogLevel, Payload, parse_envelope, sanitize, sanitize_callback,
    sanitize_detection, sanitize_instance, sanitize_listener, sanitize_payload,
};

/// Resolves the `c4` binary path: `C4_BIN` env var, then `../c4` beside the console exe,
/// then `"c4"` on `PATH`.
pub fn resolve_c4_bin() -> PathBuf {
    if let Some(explicit) = std::env::var_os("C4_BIN")
        && !explicit.is_empty()
    {
        return PathBuf::from(explicit);
    }
    if let Ok(exe) = std::env::current_exe()
        && let Some(dir) = exe.parent()
    {
        let sibling = dir.join("c4");
        if sibling.is_file() {
            return sibling;
        }
    }
    PathBuf::from("c4")
}

fn short_ts(rfc3339: &str) -> String {
    if let Some((_, time_part)) = rfc3339.split_once('T') {
        let base = time_part.split('.').next().unwrap_or(time_part);
        return if base.ends_with('Z') {
            base.to_string()
        } else {
            format!("{base}Z")
        };
    }
    sanitize(rfc3339)
}

fn run_json_command<T: DeserializeOwned>(
    c4_bin: &Path,
    args: &[&str],
    expected_command: &str,
    logs: &mut Vec<LogEntry>,
) -> Result<(T, String), String> {
    let source = format!("c4 {} -o json", args.join(" "));
    let out = Command::new(c4_bin)
        .args(args)
        .args(["-o", "json"])
        .output()
        .map_err(|err| {
            let msg = format!("failed to run {}: {err}", c4_bin.display());
            logs.push(LogEntry {
                timestamp: "local".into(),
                level: LogLevel::Error,
                source: source.clone(),
                message: sanitize(&msg),
            });
            msg
        })?;

    let stderr = sanitize(String::from_utf8_lossy(&out.stderr).trim());
    if !out.status.success() {
        let code = out
            .status
            .code()
            .map_or_else(|| "signal".to_string(), |c| c.to_string());
        let detail = if stderr.is_empty() {
            format!("exit {code} with empty stderr")
        } else {
            format!("exit {code}: {stderr}")
        };
        logs.push(LogEntry {
            timestamp: "local".into(),
            level: LogLevel::Error,
            source,
            message: detail.clone(),
        });
        return Err(detail);
    }

    let stdout = String::from_utf8(out.stdout).map_err(|err| {
        let msg = format!("non-UTF-8 stdout from `{source}`: {err}");
        logs.push(LogEntry {
            timestamp: "local".into(),
            level: LogLevel::Error,
            source: source.clone(),
            message: sanitize(&msg),
        });
        msg
    })?;

    let env = parse_envelope::<T>(&stdout, expected_command).inspect_err(|msg| {
        logs.push(LogEntry {
            timestamp: "local".into(),
            level: LogLevel::Error,
            source: source.clone(),
            message: sanitize(msg),
        });
    })?;

    let ts = short_ts(&env.timestamp);
    for warn in &env.warnings {
        logs.push(LogEntry {
            timestamp: ts.clone(),
            level: LogLevel::Warn,
            source: source.clone(),
            message: sanitize(warn),
        });
    }
    if !stderr.is_empty() {
        logs.push(LogEntry {
            timestamp: ts.clone(),
            level: LogLevel::Warn,
            source: source.clone(),
            message: stderr,
        });
    }
    logs.push(LogEntry {
        timestamp: ts,
        level: LogLevel::Info,
        source,
        message: format!("Received schema {} envelope", sanitize(&env.schema_version)),
    });
    Ok((env.data, env.timestamp))
}

/// Fetches a full read-only snapshot from the `c4` CLI binary.
///
/// Inventory commands (`listener list`, `callback list`, `payload list`) are allowed to fail
/// independently (for example when Mythic's `hasura_secret` is not configured) while still
/// displaying `status` and `detect` rows alongside the error in the Logs tab.
pub fn fetch_snapshot(c4_bin: &Path) -> ConsoleSnapshot {
    let mut logs = Vec::new();
    let mut last_refresh = "unavailable".to_string();
    let mut errors = Vec::new();

    let instances = match run_json_command::<Vec<InstanceStatus>>(
        c4_bin,
        &["status"],
        "status",
        &mut logs,
    ) {
        Ok((items, ts)) => {
            last_refresh = sanitize(&ts);
            items.into_iter().map(sanitize_instance).collect()
        }
        Err(err) => {
            errors.push(format!("status: {err}"));
            Vec::new()
        }
    };

    let detections = match run_json_command::<Vec<DetectionResult>>(
        c4_bin,
        &["detect"],
        "detect",
        &mut logs,
    ) {
        Ok((items, ts)) => {
            if last_refresh == "unavailable" {
                last_refresh = sanitize(&ts);
            }
            items.into_iter().map(sanitize_detection).collect()
        }
        Err(err) => {
            errors.push(format!("detect: {err}"));
            Vec::new()
        }
    };

    let listeners = match run_json_command::<Vec<Listener>>(
        c4_bin,
        &["listener", "list"],
        "listener list",
        &mut logs,
    ) {
        Ok((items, _)) => items.into_iter().map(sanitize_listener).collect(),
        Err(err) => {
            errors.push(format!("listeners: {err}"));
            Vec::new()
        }
    };

    let callbacks = match run_json_command::<Vec<Callback>>(
        c4_bin,
        &["callback", "list"],
        "callback list",
        &mut logs,
    ) {
        Ok((items, _)) => items.into_iter().map(sanitize_callback).collect(),
        Err(err) => {
            errors.push(format!("callbacks: {err}"));
            Vec::new()
        }
    };

    let payloads = match run_json_command::<Vec<Payload>>(
        c4_bin,
        &["payload", "list"],
        "payload list",
        &mut logs,
    ) {
        Ok((items, _)) => items.into_iter().map(sanitize_payload).collect(),
        Err(err) => {
            errors.push(format!("payloads: {err}"));
            Vec::new()
        }
    };

    let has_error = !errors.is_empty();
    let status_banner = if errors.is_empty() {
        format!(
            "Synced via {} · {} instance(s), {} listener(s), {} callback(s), {} payload(s)",
            c4_bin.display(),
            instances.len(),
            listeners.len(),
            callbacks.len(),
            payloads.len()
        )
    } else {
        format!("Partial sync ({} error(s)): {}", errors.len(), errors[0])
    };

    ConsoleSnapshot {
        mode: DataMode::Live,
        instances,
        detections,
        listeners,
        callbacks,
        payloads,
        logs,
        schema_version: EXPECTED_SCHEMA_VERSION.to_string(),
        last_refresh,
        status_banner: sanitize(&status_banner),
        has_error,
    }
}
