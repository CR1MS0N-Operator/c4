//! Data model matching C4's versioned `v1` stdout JSON contract (`docs/JSON-CONTRACT.md`).

use serde::Deserialize;
use serde::de::DeserializeOwned;

pub const EXPECTED_SCHEMA_VERSION: &str = "v1";

#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
pub struct Envelope<T> {
    pub schema_version: String,
    pub command: String,
    pub timestamp: String,
    pub data: T,
    #[serde(default)]
    pub warnings: Vec<String>,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
pub struct InstanceStatus {
    pub name: String,
    #[serde(rename = "type")]
    pub c2_type: String,
    pub status: String,
    #[serde(default)]
    pub host: String,
    #[serde(default)]
    pub version: String,
    #[serde(default)]
    pub message: String,
    pub provider_kind: String,
    #[serde(default)]
    pub capabilities: Vec<String>,
}

#[derive(Clone, Debug, Deserialize, PartialEq)]
pub struct DetectionResult {
    pub name: String,
    #[serde(rename = "type")]
    pub c2_type: String,
    #[serde(default)]
    pub path: String,
    pub running: bool,
    #[serde(default)]
    pub port: i32,
    pub confidence: f64,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
pub struct Listener {
    pub id: String,
    pub name: String,
    #[serde(rename = "type")]
    pub listener_type: String,
    #[serde(default)]
    pub host: String,
    #[serde(default)]
    pub port: i32,
    pub status: String,
    pub provider: String,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
pub struct Callback {
    pub id: String,
    #[serde(default)]
    pub listener: String,
    pub agent: String,
    #[serde(default)]
    pub host: String,
    #[serde(default)]
    pub user: String,
    #[serde(default)]
    pub pid: i32,
    pub status: String,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
pub struct Payload {
    pub id: String,
    pub name: String,
    #[serde(rename = "type")]
    pub payload_type: String,
    #[serde(default)]
    pub format: String,
    #[serde(default)]
    pub file_path: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum LogLevel {
    Info,
    Warn,
    Error,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct LogEntry {
    pub timestamp: String,
    pub level: LogLevel,
    pub source: String,
    pub message: String,
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Tab {
    #[default]
    Overview,
    Listeners,
    Callbacks,
    Payloads,
    Logs,
}

impl Tab {
    pub const ALL: [Tab; 5] = [
        Tab::Overview,
        Tab::Listeners,
        Tab::Callbacks,
        Tab::Payloads,
        Tab::Logs,
    ];

    pub fn label(self) -> &'static str {
        match self {
            Tab::Overview => "Overview",
            Tab::Listeners => "Listeners",
            Tab::Callbacks => "Callbacks",
            Tab::Payloads => "Payloads",
            Tab::Logs => "Logs",
        }
    }

    pub fn key(self) -> &'static str {
        match self {
            Tab::Overview => "tab-overview",
            Tab::Listeners => "tab-listeners",
            Tab::Callbacks => "tab-callbacks",
            Tab::Payloads => "tab-payloads",
            Tab::Logs => "tab-logs",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum DataMode {
    Live,
    Demo,
}

impl DataMode {
    pub fn badge(self) -> &'static str {
        match self {
            DataMode::Live => "LIVE",
            DataMode::Demo => "DEMO",
        }
    }
}

#[derive(Clone, Debug)]
pub struct ConsoleState {
    pub tab: Tab,
    pub mode: DataMode,
    pub instances: Vec<InstanceStatus>,
    pub detections: Vec<DetectionResult>,
    pub listeners: Vec<Listener>,
    pub callbacks: Vec<Callback>,
    pub payloads: Vec<Payload>,
    pub logs: Vec<LogEntry>,
    pub schema_version: String,
    pub last_refresh: String,
    pub status_banner: String,
    pub has_error: bool,
}

impl Default for ConsoleState {
    fn default() -> Self {
        Self {
            tab: Tab::Overview,
            mode: DataMode::Demo,
            instances: Vec::new(),
            detections: Vec::new(),
            listeners: Vec::new(),
            callbacks: Vec::new(),
            payloads: Vec::new(),
            logs: Vec::new(),
            schema_version: EXPECTED_SCHEMA_VERSION.to_string(),
            last_refresh: "not yet synced".to_string(),
            status_banner: "Waiting for c4 -o json snapshot".to_string(),
            has_error: false,
        }
    }
}

impl ConsoleState {
    pub fn running_count(&self) -> usize {
        self.instances
            .iter()
            .filter(|i| i.status.eq_ignore_ascii_case("running"))
            .count()
    }

    pub fn apply_snapshot(&mut self, snapshot: ConsoleSnapshot) {
        self.mode = snapshot.mode;
        self.instances = snapshot.instances;
        self.detections = snapshot.detections;
        self.listeners = snapshot.listeners;
        self.callbacks = snapshot.callbacks;
        self.payloads = snapshot.payloads;
        self.logs = snapshot.logs;
        self.schema_version = snapshot.schema_version;
        self.last_refresh = snapshot.last_refresh;
        self.status_banner = snapshot.status_banner;
        self.has_error = snapshot.has_error;
    }
}

#[derive(Clone, Debug)]
pub struct ConsoleSnapshot {
    pub mode: DataMode,
    pub instances: Vec<InstanceStatus>,
    pub detections: Vec<DetectionResult>,
    pub listeners: Vec<Listener>,
    pub callbacks: Vec<Callback>,
    pub payloads: Vec<Payload>,
    pub logs: Vec<LogEntry>,
    pub schema_version: String,
    pub last_refresh: String,
    pub status_banner: String,
    pub has_error: bool,
}

/// Strips control characters (including ANSI escapes) defensively before rendering.
pub fn sanitize(input: &str) -> String {
    input.chars().filter(|c| !c.is_control()).collect()
}

/// Parses and validates a single `v1` JSON envelope produced by `c4 -o json`.
pub fn parse_envelope<T: DeserializeOwned>(
    raw: &str,
    expected_command: &str,
) -> Result<Envelope<T>, String> {
    let env: Envelope<T> = serde_json::from_str(raw)
        .map_err(|err| format!("invalid JSON from `c4 {expected_command}`: {err}"))?;
    if env.schema_version != EXPECTED_SCHEMA_VERSION {
        return Err(format!(
            "unsupported schema_version {:?} from `c4 {expected_command}` (expected {:?})",
            sanitize(&env.schema_version),
            EXPECTED_SCHEMA_VERSION
        ));
    }
    if env.command != expected_command {
        return Err(format!(
            "unexpected command {:?} in envelope (expected {:?})",
            sanitize(&env.command),
            expected_command
        ));
    }
    Ok(env)
}

pub fn sanitize_instance(mut item: InstanceStatus) -> InstanceStatus {
    item.name = sanitize(&item.name);
    item.c2_type = sanitize(&item.c2_type);
    item.status = sanitize(&item.status);
    item.host = sanitize(&item.host);
    item.version = sanitize(&item.version);
    item.message = sanitize(&item.message);
    item.provider_kind = sanitize(&item.provider_kind);
    item.capabilities = item.capabilities.into_iter().map(|c| sanitize(&c)).collect();
    item
}

pub fn sanitize_detection(mut item: DetectionResult) -> DetectionResult {
    item.name = sanitize(&item.name);
    item.c2_type = sanitize(&item.c2_type);
    item.path = sanitize(&item.path);
    item
}

pub fn sanitize_listener(mut item: Listener) -> Listener {
    item.id = sanitize(&item.id);
    item.name = sanitize(&item.name);
    item.listener_type = sanitize(&item.listener_type);
    item.host = sanitize(&item.host);
    item.status = sanitize(&item.status);
    item.provider = sanitize(&item.provider);
    item
}

pub fn sanitize_callback(mut item: Callback) -> Callback {
    item.id = sanitize(&item.id);
    item.listener = sanitize(&item.listener);
    item.agent = sanitize(&item.agent);
    item.host = sanitize(&item.host);
    item.user = sanitize(&item.user);
    item.status = sanitize(&item.status);
    item
}

pub fn sanitize_payload(mut item: Payload) -> Payload {
    item.id = sanitize(&item.id);
    item.name = sanitize(&item.name);
    item.payload_type = sanitize(&item.payload_type);
    item.format = sanitize(&item.format);
    item.file_path = sanitize(&item.file_path);
    item
}

/// Deterministic synthetic fixture used for headless `--snap` visual regression scenes.
/// Uses documentation addresses only (`127.0.0.1` and RFC 5737 `192.0.2.0/24`).
pub fn demo_snapshot() -> ConsoleSnapshot {
    ConsoleSnapshot {
        mode: DataMode::Demo,
        schema_version: EXPECTED_SCHEMA_VERSION.to_string(),
        last_refresh: "2026-12-28T18:00:00Z".to_string(),
        status_banner: "Synthetic demo fixture · no live C2 endpoint queried".to_string(),
        has_error: false,
        instances: vec![
            InstanceStatus {
                name: "mythic".into(),
                c2_type: "Mythic".into(),
                status: "Running".into(),
                host: "127.0.0.1:7443".into(),
                version: "3.3.1".into(),
                message: "9/9 containers running; endpoint healthy".into(),
                provider_kind: "native".into(),
                capabilities: vec![
                    "lifecycle".into(),
                    "status".into(),
                    "listeners".into(),
                    "callbacks".into(),
                    "payloads".into(),
                ],
            },
            InstanceStatus {
                name: "adaptix".into(),
                c2_type: "Adaptix".into(),
                status: "Stopped".into(),
                host: "127.0.0.1:4321".into(),
                version: "".into(),
                message: "runtime container stopped (REST API pending spike)".into(),
                provider_kind: "native".into(),
                capabilities: vec!["lifecycle".into(), "status".into()],
            },
            InstanceStatus {
                name: "sliver".into(),
                c2_type: "Sliver".into(),
                status: "Running".into(),
                host: "127.0.0.1:31337".into(),
                version: "".into(),
                message: "multiplayer listener reachable (lifecycle-only)".into(),
                provider_kind: "native".into(),
                capabilities: vec!["lifecycle".into(), "status".into()],
            },
            InstanceStatus {
                name: "rangec2".into(),
                c2_type: "Exec".into(),
                status: "Running".into(),
                host: "127.0.0.1:9443".into(),
                version: "".into(),
                message: "tracked process group verified via deploy token".into(),
                provider_kind: "exec".into(),
                capabilities: vec!["lifecycle".into(), "status".into()],
            },
        ],
        detections: vec![
            DetectionResult {
                name: "mythic".into(),
                c2_type: "Mythic".into(),
                path: "/opt/lab/mythic".into(),
                running: true,
                port: 7443,
                confidence: 0.95,
            },
            DetectionResult {
                name: "sliver".into(),
                c2_type: "Sliver".into(),
                path: "/opt/lab/sliver".into(),
                running: true,
                port: 31337,
                confidence: 0.85,
            },
            DetectionResult {
                name: "havoc".into(),
                c2_type: "Havoc".into(),
                path: "/opt/lab/havoc".into(),
                running: false,
                port: 0,
                confidence: 0.80,
            },
        ],
        listeners: vec![
            Listener {
                id: "1".into(),
                name: "http-edge".into(),
                listener_type: "http".into(),
                host: "192.0.2.10".into(),
                port: 80,
                status: "Running".into(),
                provider: "Mythic".into(),
            },
            Listener {
                id: "2".into(),
                name: "https-primary".into(),
                listener_type: "https".into(),
                host: "192.0.2.10".into(),
                port: 443,
                status: "Running".into(),
                provider: "Mythic".into(),
            },
            Listener {
                id: "3".into(),
                name: "dns-backup".into(),
                listener_type: "dns".into(),
                host: "192.0.2.11".into(),
                port: 53,
                status: "Stopped".into(),
                provider: "Mythic".into(),
            },
        ],
        callbacks: vec![
            Callback {
                id: "101".into(),
                listener: "https-primary".into(),
                agent: "medusa".into(),
                host: "ws-blue-01".into(),
                user: "lab-user".into(),
                pid: 4120,
                status: "Running".into(),
            },
            Callback {
                id: "102".into(),
                listener: "http-edge".into(),
                agent: "apollo".into(),
                host: "srv-dmz-02".into(),
                user: "svc-app".into(),
                pid: 2844,
                status: "Running".into(),
            },
        ],
        payloads: vec![
            Payload {
                id: "p1".into(),
                name: "medusa-smoke-py".into(),
                payload_type: "medusa".into(),
                format: "python".into(),
                file_path: "8a1c-44b0-demo-0001".into(),
            },
            Payload {
                id: "p2".into(),
                name: "apollo-win64-exe".into(),
                payload_type: "apollo".into(),
                format: "exe".into(),
                file_path: "9d2e-77c1-demo-0002".into(),
            },
        ],
        logs: vec![
            LogEntry {
                timestamp: "18:00:00Z".into(),
                level: LogLevel::Info,
                source: "c4 status -o json".into(),
                message: "Received schema v1 envelope (4 instances)".into(),
            },
            LogEntry {
                timestamp: "18:00:00Z".into(),
                level: LogLevel::Info,
                source: "c4 detect -o json".into(),
                message: "Received schema v1 envelope (3 detections)".into(),
            },
            LogEntry {
                timestamp: "18:00:01Z".into(),
                level: LogLevel::Info,
                source: "c4 listener list -o json".into(),
                message: "Received schema v1 envelope (3 listeners)".into(),
            },
            LogEntry {
                timestamp: "18:00:01Z".into(),
                level: LogLevel::Warn,
                source: "adaptix".into(),
                message: "Read-only listener/callback API not enabled yet (see docs/ADAPTIX-SLIVER-API-SPIKE.md)".into(),
            },
            LogEntry {
                timestamp: "18:00:01Z".into(),
                level: LogLevel::Info,
                source: "c4 callback list -o json".into(),
                message: "Received schema v1 envelope (2 callbacks)".into(),
            },
            LogEntry {
                timestamp: "18:00:01Z".into(),
                level: LogLevel::Info,
                source: "c4 payload list -o json".into(),
                message: "Received schema v1 envelope (2 payloads)".into(),
            },
        ],
    }
}

pub fn empty_snapshot() -> ConsoleSnapshot {
    ConsoleSnapshot {
        mode: DataMode::Live,
        schema_version: EXPECTED_SCHEMA_VERSION.to_string(),
        last_refresh: "2026-12-28T18:00:00Z".to_string(),
        status_banner: "Synced via c4 -o json · no C2 instances configured".to_string(),
        has_error: false,
        instances: Vec::new(),
        detections: Vec::new(),
        listeners: Vec::new(),
        callbacks: Vec::new(),
        payloads: Vec::new(),
        logs: vec![LogEntry {
            timestamp: "18:00:00Z".into(),
            level: LogLevel::Info,
            source: "c4 status -o json".into(),
            message: "Received schema v1 envelope (0 instances)".into(),
        }],
    }
}

pub fn error_snapshot() -> ConsoleSnapshot {
    ConsoleSnapshot {
        mode: DataMode::Live,
        schema_version: EXPECTED_SCHEMA_VERSION.to_string(),
        last_refresh: "2026-12-28T18:00:00Z".to_string(),
        status_banner: "c4 status failed: hasura_secret not configured".to_string(),
        has_error: true,
        instances: vec![InstanceStatus {
            name: "mythic".into(),
            c2_type: "Mythic".into(),
            status: "Unreachable".into(),
            host: "127.0.0.1:7443".into(),
            version: "latest".into(),
            message: "compose status unknown; endpoint unreachable".into(),
            provider_kind: "native".into(),
            capabilities: vec![
                "lifecycle".into(),
                "status".into(),
                "listeners".into(),
                "callbacks".into(),
                "payloads".into(),
            ],
        }],
        detections: Vec::new(),
        listeners: Vec::new(),
        callbacks: Vec::new(),
        payloads: Vec::new(),
        logs: vec![
            LogEntry {
                timestamp: "18:00:00Z".into(),
                level: LogLevel::Error,
                source: "c4 listener list -o json".into(),
                message: "exit 1: hasura_secret not configured — set it via C4_MYTHIC_HASURA_SECRET_FILE or c4 config set".into(),
            },
            LogEntry {
                timestamp: "18:00:00Z".into(),
                level: LogLevel::Error,
                source: "c4 callback list -o json".into(),
                message: "exit 1: hasura_secret not configured".into(),
            },
        ],
    }
}
