//! View layer for C4 Console.

use rune::tok::{self, TextStyle, Theme, type_};
use rune::{Color, Cx, El, col, el, oklch, row, text};

use crate::c4;
use crate::model::{
    Callback, ConsoleState, DataMode, DetectionResult, InstanceStatus, Listener, LogEntry,
    LogLevel, Payload, Tab,
};

struct Palette {
    t: Theme,
    accent: Color,
    accent_dim: Color,
    ok: Color,
    ok_dim: Color,
    warn: Color,
    warn_dim: Color,
    danger: Color,
    danger_dim: Color,
    surface_alt: Color,
    mono: TextStyle,
    mono_sm: TextStyle,
    heading: TextStyle,
    kpi: TextStyle,
    small: TextStyle,
}

impl Palette {
    fn new(dark: bool) -> Self {
        let t = tok::theme(dark);
        let accent = if dark {
            oklch(0.68, 0.16, 250.0)
        } else {
            oklch(0.52, 0.17, 250.0)
        };
        let ok = if dark {
            oklch(0.72, 0.16, 152.0)
        } else {
            oklch(0.50, 0.16, 152.0)
        };
        let warn = if dark {
            oklch(0.78, 0.15, 75.0)
        } else {
            oklch(0.58, 0.15, 70.0)
        };
        let danger = if dark {
            oklch(0.68, 0.19, 25.0)
        } else {
            oklch(0.52, 0.19, 25.0)
        };
        let surface_alt = if dark {
            oklch(0.21, 0.005, 265.0)
        } else {
            oklch(0.975, 0.003, 265.0)
        };
        Self {
            t,
            accent,
            accent_dim: accent.alpha(if dark { 0.18 } else { 0.12 }),
            ok,
            ok_dim: ok.alpha(if dark { 0.18 } else { 0.12 }),
            warn,
            warn_dim: warn.alpha(if dark { 0.18 } else { 0.12 }),
            danger,
            danger_dim: danger.alpha(if dark { 0.18 } else { 0.12 }),
            surface_alt,
            mono: TextStyle::new(12.0, 400.0).mono(),
            mono_sm: TextStyle::new(11.0, 500.0).mono(),
            heading: TextStyle::new(17.0, 650.0),
            kpi: TextStyle::new(22.0, 650.0).mono(),
            small: TextStyle::new(11.5, 450.0),
        }
    }

    fn status_colors(&self, status: &str) -> (Color, Color) {
        if status.eq_ignore_ascii_case("running") {
            (self.ok, self.ok_dim)
        } else if status.eq_ignore_ascii_case("stopped")
            || status.eq_ignore_ascii_case("not deployed")
            || status.eq_ignore_ascii_case("not configured")
        {
            (self.t.text_secondary, self.t.control_track)
        } else if status.eq_ignore_ascii_case("degraded") || status.eq_ignore_ascii_case("unhealthy")
        {
            (self.warn, self.warn_dim)
        } else {
            (self.danger, self.danger_dim)
        }
    }
}

fn pill(label: &str, fg: Color, bg: Color, style: TextStyle) -> El {
    row()
        .px(8.0)
        .py(3.0)
        .radius(5.0)
        .center_y()
        .fill(bg)
        .child(text(label).font(style).color(fg))
}

fn header(s: &ConsoleState, p: &Palette) -> El {
    let mode_colors = match s.mode {
        DataMode::Live => (p.ok, p.ok_dim),
        DataMode::Demo => (p.warn, p.warn_dim),
    };
    let left = row()
        .center_y()
        .gap(10.0)
        .child(
            row()
                .size(26.0, 26.0)
                .radius(6.0)
                .center()
                .fill(p.accent_dim)
                .border(1.0, p.accent.alpha(0.45))
                .child(text("C4").font(TextStyle::new(11.0, 700.0).mono()).color(p.accent)),
        )
        .child(text("C4 Console").font(p.heading).color(p.t.text))
        .child(pill(
            &format!("schema {}", s.schema_version),
            p.t.text_secondary,
            p.t.control_track,
            p.mono_sm,
        ))
        .child(pill(s.mode.badge(), mode_colors.0, mode_colors.1, p.mono_sm));

    let refresh_btn = row()
        .key("btn-refresh")
        .role("button")
        .label("Refresh live status from c4 CLI")
        .focusable(true)
        .px(12.0)
        .py(6.0)
        .radius(6.0)
        .center_y()
        .gap(6.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border)
        .on_press(|s: &mut ConsoleState| {
            let bin = c4::resolve_c4_bin();
            let snap = c4::fetch_snapshot(&bin);
            s.apply_snapshot(snap);
        })
        .child(text("Refresh").font(type_::LABEL).color(p.t.text));

    let right = row()
        .center_y()
        .gap(12.0)
        .child(
            text(&s.last_refresh)
                .font(p.mono_sm)
                .color(p.t.text_secondary),
        )
        .child(refresh_btn);

    row()
        .w_full()
        .px(20.0)
        .py(12.0)
        .center_y()
        .justify_between()
        .fill(p.surface_alt)
        .child(left)
        .child(right)
}

fn tab_bar(s: &ConsoleState, p: &Palette) -> El {
    let mut bar = row().w_full().px(20.0).gap(4.0).fill(p.surface_alt);
    for tab in Tab::ALL {
        let active = s.tab == tab;
        let count = match tab {
            Tab::Overview => s.instances.len(),
            Tab::Listeners => s.listeners.len(),
            Tab::Callbacks => s.callbacks.len(),
            Tab::Payloads => s.payloads.len(),
            Tab::Logs => s.logs.len(),
        };
        let btn = col()
            .key(tab.key())
            .role("tab")
            .label(tab.label())
            .checked(active)
            .focusable(true)
            .px(12.0)
            .py(8.0)
            .gap(6.0)
            .center_y()
            .on_press(move |s: &mut ConsoleState| s.tab = tab)
            .child(
                row()
                    .gap(6.0)
                    .center_y()
                    .child(
                        text(tab.label())
                            .font(type_::LABEL)
                            .color(if active { p.t.text } else { p.t.text_secondary }),
                    )
                    .child(pill(
                        &count.to_string(),
                        if active { p.accent } else { p.t.text_secondary },
                        if active { p.accent_dim } else { p.t.control_track },
                        p.mono_sm,
                    )),
            )
            .child(
                el().w_full()
                    .h(2.0)
                    .radius(1.0)
                    .fill(if active { p.accent } else { Color::TRANSPARENT }),
            );
        bar = bar.child(btn);
    }
    col()
        .w_full()
        .child(bar)
        .child(el().w_full().h(1.0).fill(p.t.separator))
}

fn kpi_card(label: &str, value: usize, sub: &str, color: Color, p: &Palette) -> El {
    col()
        .grow(1.0)
        .px(14.0)
        .py(12.0)
        .gap(4.0)
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border)
        .child(text(label).font(type_::SECTION).color(p.t.text_secondary))
        .child(text(value.to_string()).font(p.kpi).color(color))
        .child(text(sub).font(p.small).color(p.t.text_secondary))
}

fn instance_card(inst: &InstanceStatus, p: &Palette) -> El {
    let (fg, bg) = p.status_colors(&inst.status);
    let mut caps = row().gap(5.0).center_y();
    for cap in &inst.capabilities {
        caps = caps.child(pill(cap, p.t.text_secondary, p.t.control_track, p.mono_sm));
    }
    let host = if inst.host.is_empty() {
        "-"
    } else {
        inst.host.as_str()
    };
    let version = if inst.version.is_empty() {
        "n/a"
    } else {
        inst.version.as_str()
    };

    col()
        .grow(1.0)
        .px(14.0)
        .py(11.0)
        .gap(7.0)
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border)
        .child(
            row()
                .w_full()
                .justify_between()
                .center_y()
                .child(
                    row()
                        .gap(7.0)
                        .center_y()
                        .child(el().size(8.0, 8.0).radius(4.0).fill(fg))
                        .child(text(&inst.name).font(type_::TITLE).color(p.t.text))
                        .child(pill(&inst.c2_type, p.accent, p.accent_dim, p.mono_sm))
                        .child(pill(
                            &inst.provider_kind,
                            p.t.text_secondary,
                            p.t.control_track,
                            p.mono_sm,
                        )),
                )
                .child(pill(&inst.status, fg, bg, p.mono_sm)),
        )
        .child(
            row()
                .w_full()
                .gap(16.0)
                .center_y()
                .child(
                    row()
                        .gap(6.0)
                        .center_y()
                        .child(text("Host").font(p.small).color(p.t.text_secondary))
                        .child(text(host).font(p.mono).color(p.t.text)),
                )
                .child(
                    row()
                        .gap(6.0)
                        .center_y()
                        .child(text("Version").font(p.small).color(p.t.text_secondary))
                        .child(text(version).font(p.mono).color(p.t.text)),
                ),
        )
        .child(
            text(if inst.message.is_empty() {
                "No additional status message."
            } else {
                inst.message.as_str()
            })
            .w_full()
            .wrap()
            .font(p.small)
            .color(p.t.text_secondary),
        )
        .child(caps)
}

fn detection_row(det: &DetectionResult, p: &Palette) -> El {
    let (state_lbl, fg, bg) = if det.running {
        ("running", p.ok, p.ok_dim)
    } else {
        ("idle", p.t.text_secondary, p.t.control_track)
    };
    let port = if det.port > 0 {
        det.port.to_string()
    } else {
        "-".to_string()
    };
    let path = if det.path.is_empty() {
        "-"
    } else {
        det.path.as_str()
    };
    row()
        .w_full()
        .px(12.0)
        .py(8.0)
        .center_y()
        .gap(12.0)
        .child(text(&det.name).w(100.0).font(p.mono).color(p.t.text))
        .child(text(&det.c2_type).w(80.0).font(p.small).color(p.t.text_secondary))
        .child(text(path).grow(1.0).font(p.mono).color(p.t.text_secondary))
        .child(text(port).w(64.0).font(p.mono).color(p.t.text))
        .child(
            text(format!("{:.0}%", det.confidence * 100.0))
                .w(60.0)
                .font(p.mono)
                .color(p.t.text_secondary),
        )
        .child(row().w(84.0).child(pill(state_lbl, fg, bg, p.mono_sm)))
}

fn empty_panel(title: &str, detail: &str, p: &Palette) -> El {
    col()
        .w_full()
        .px(20.0)
        .py(28.0)
        .gap(6.0)
        .center()
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border)
        .child(text(title).font(type_::TITLE).color(p.t.text))
        .child(text(detail).font(p.small).color(p.t.text_secondary))
}

fn overview_view(s: &ConsoleState, p: &Palette) -> El {
    let kpis = row()
        .w_full()
        .gap(12.0)
        .child(kpi_card("INSTANCES", s.instances.len(), "configured", p.t.text, p))
        .child(kpi_card(
            "RUNNING",
            s.running_count(),
            "healthy or reachable",
            p.ok,
            p,
        ))
        .child(kpi_card("LISTENERS", s.listeners.len(), "reported via v1", p.accent, p))
        .child(kpi_card("CALLBACKS", s.callbacks.len(), "active sessions", p.warn, p));

    let mut inst_col = col().w_full().gap(8.0).child(
        text("Instances")
            .font(type_::SECTION)
            .color(p.t.text_secondary),
    );
    if s.instances.is_empty() {
        inst_col = inst_col.child(empty_panel(
            "No C2 instances reported",
            "Configure Mythic, Adaptix, Sliver, or an exec provider in c4.toml and click Refresh.",
            p,
        ));
    } else {
        for pair in s.instances.chunks(2) {
            let mut grid_row = row().w_full().gap(12.0).child(instance_card(&pair[0], p));
            if let Some(second) = pair.get(1) {
                grid_row = grid_row.child(instance_card(second, p));
            } else {
                grid_row = grid_row.child(el().grow(1.0));
            }
            inst_col = inst_col.child(grid_row);
        }
    }

    let mut det_col = col().w_full().gap(6.0).child(
        text("Detected Frameworks")
            .font(type_::SECTION)
            .color(p.t.text_secondary),
    );
    if s.detections.is_empty() {
        det_col = det_col.child(empty_panel(
            "No frameworks detected",
            "Run `c4 detect -o json` or click Refresh to scan local paths, Docker, and processes.",
            p,
        ));
    } else {
        let mut table = col()
            .w_full()
            .radius(8.0)
            .fill(p.t.card)
            .border(1.0, p.t.card_border);
        table = table.child(
            row()
                .w_full()
                .px(12.0)
                .py(7.0)
                .gap(12.0)
                .fill(p.surface_alt)
                .child(text("NAME").w(100.0).font(p.mono_sm).color(p.t.text_secondary))
                .child(text("TYPE").w(80.0).font(p.mono_sm).color(p.t.text_secondary))
                .child(text("PATH").grow(1.0).font(p.mono_sm).color(p.t.text_secondary))
                .child(text("PORT").w(64.0).font(p.mono_sm).color(p.t.text_secondary))
                .child(text("CONF").w(60.0).font(p.mono_sm).color(p.t.text_secondary))
                .child(text("STATE").w(84.0).font(p.mono_sm).color(p.t.text_secondary)),
        );
        for det in &s.detections {
            table = table
                .child(el().w_full().h(1.0).fill(p.t.separator))
                .child(detection_row(det, p));
        }
        det_col = det_col.child(table);
    }

    col().w_full().gap(16.0).child(kpis).child(inst_col).child(det_col)
}

fn listener_row(l: &Listener, p: &Palette) -> El {
    let (fg, bg) = p.status_colors(&l.status);
    let endpoint = if l.host.is_empty() {
        format!(":{}", l.port)
    } else {
        format!("{}:{}", l.host, l.port)
    };
    row()
        .w_full()
        .px(12.0)
        .py(9.0)
        .center_y()
        .gap(12.0)
        .child(text(&l.id).w(48.0).font(p.mono).color(p.t.text_secondary))
        .child(text(&l.name).grow(1.0).font(type_::LABEL).color(p.t.text))
        .child(text(&l.listener_type).w(90.0).font(p.mono).color(p.t.text_secondary))
        .child(text(endpoint).w(170.0).font(p.mono).color(p.t.text))
        .child(text(&l.provider).w(90.0).font(p.small).color(p.t.text_secondary))
        .child(row().w(96.0).child(pill(&l.status, fg, bg, p.mono_sm)))
}

fn listeners_view(s: &ConsoleState, p: &Palette) -> El {
    if s.listeners.is_empty() {
        return empty_panel(
            "No listeners available",
            "Mythic listeners appear here when configured. Adaptix and Sliver read-only APIs are tracked in docs/ADAPTIX-SLIVER-API-SPIKE.md.",
            p,
        );
    }
    let mut table = col()
        .w_full()
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border);
    table = table.child(
        row()
            .w_full()
            .px(12.0)
            .py(8.0)
            .gap(12.0)
            .fill(p.surface_alt)
            .child(text("ID").w(48.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("NAME").grow(1.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("TYPE").w(90.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("ENDPOINT").w(170.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("PROVIDER").w(90.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("STATUS").w(96.0).font(p.mono_sm).color(p.t.text_secondary)),
    );
    for l in &s.listeners {
        table = table
            .child(el().w_full().h(1.0).fill(p.t.separator))
            .child(listener_row(l, p));
    }
    col()
        .w_full()
        .gap(10.0)
        .child(text("Listeners").font(type_::SECTION).color(p.t.text_secondary))
        .child(table)
}

fn callback_row(c: &Callback, p: &Palette) -> El {
    let (fg, bg) = p.status_colors(&c.status);
    row()
        .w_full()
        .px(12.0)
        .py(9.0)
        .center_y()
        .gap(12.0)
        .child(text(&c.id).w(56.0).font(p.mono).color(p.t.text_secondary))
        .child(text(&c.agent).w(120.0).font(type_::LABEL).color(p.t.text))
        .child(text(&c.host).grow(1.0).font(p.mono).color(p.t.text))
        .child(text(&c.user).w(120.0).font(p.mono).color(p.t.text_secondary))
        .child(text(c.pid.to_string()).w(70.0).font(p.mono).color(p.t.text_secondary))
        .child(text(&c.listener).w(130.0).font(p.small).color(p.t.text_secondary))
        .child(row().w(92.0).child(pill(&c.status, fg, bg, p.mono_sm)))
}

fn callbacks_view(s: &ConsoleState, p: &Palette) -> El {
    if s.callbacks.is_empty() {
        return empty_panel(
            "No active callbacks",
            "Callbacks returned by `c4 callback list -o json` appear in this table.",
            p,
        );
    }
    let mut table = col()
        .w_full()
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border);
    table = table.child(
        row()
            .w_full()
            .px(12.0)
            .py(8.0)
            .gap(12.0)
            .fill(p.surface_alt)
            .child(text("ID").w(56.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("AGENT").w(120.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("HOST").grow(1.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("USER").w(120.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("PID").w(70.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("LISTENER").w(130.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("STATUS").w(92.0).font(p.mono_sm).color(p.t.text_secondary)),
    );
    for c in &s.callbacks {
        table = table
            .child(el().w_full().h(1.0).fill(p.t.separator))
            .child(callback_row(c, p));
    }
    col()
        .w_full()
        .gap(10.0)
        .child(text("Callbacks").font(type_::SECTION).color(p.t.text_secondary))
        .child(table)
}

fn payload_row(item: &Payload, p: &Palette) -> El {
    let uuid = if item.file_path.is_empty() {
        "-"
    } else {
        item.file_path.as_str()
    };
    row()
        .w_full()
        .px(12.0)
        .py(9.0)
        .center_y()
        .gap(12.0)
        .child(text(&item.id).w(56.0).font(p.mono).color(p.t.text_secondary))
        .child(text(&item.name).grow(1.0).font(type_::LABEL).color(p.t.text))
        .child(text(&item.payload_type).w(120.0).font(p.mono).color(p.t.text_secondary))
        .child(text(&item.format).w(100.0).font(p.mono).color(p.t.text))
        .child(text(uuid).w(240.0).font(p.mono).color(p.t.text_secondary))
}

fn payloads_view(s: &ConsoleState, p: &Palette) -> El {
    if s.payloads.is_empty() {
        return empty_panel(
            "No payloads recorded",
            "Payloads returned by `c4 payload list -o json` appear here (read-only inventory).",
            p,
        );
    }
    let mut table = col()
        .w_full()
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border);
    table = table.child(
        row()
            .w_full()
            .px(12.0)
            .py(8.0)
            .gap(12.0)
            .fill(p.surface_alt)
            .child(text("ID").w(56.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("NAME").grow(1.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("TYPE").w(120.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("FORMAT").w(100.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("UUID / PATH").w(240.0).font(p.mono_sm).color(p.t.text_secondary)),
    );
    for item in &s.payloads {
        table = table
            .child(el().w_full().h(1.0).fill(p.t.separator))
            .child(payload_row(item, p));
    }
    col()
        .w_full()
        .gap(10.0)
        .child(text("Payloads").font(type_::SECTION).color(p.t.text_secondary))
        .child(table)
}

fn log_row(entry: &LogEntry, p: &Palette) -> El {
    let (lvl, fg, bg) = match entry.level {
        LogLevel::Info => ("INFO", p.accent, p.accent_dim),
        LogLevel::Warn => ("WARN", p.warn, p.warn_dim),
        LogLevel::Error => ("ERROR", p.danger, p.danger_dim),
    };
    row()
        .w_full()
        .px(12.0)
        .py(8.0)
        .center_y()
        .gap(10.0)
        .child(text(&entry.timestamp).w(74.0).font(p.mono_sm).color(p.t.text_secondary))
        .child(row().w(58.0).child(pill(lvl, fg, bg, p.mono_sm)))
        .child(text(&entry.source).w(190.0).font(p.mono_sm).color(p.t.text))
        .child(text(&entry.message).grow(1.0).wrap().font(p.mono).color(p.t.text_secondary))
}

fn logs_view(s: &ConsoleState, p: &Palette) -> El {
    if s.logs.is_empty() {
        return empty_panel(
            "No CLI events yet",
            "Refresh to record `c4 -o json` invocations, envelope warnings, and sanitized stderr.",
            p,
        );
    }
    let mut table = col()
        .w_full()
        .radius(8.0)
        .fill(p.t.card)
        .border(1.0, p.t.card_border);
    table = table.child(
        row()
            .w_full()
            .px(12.0)
            .py(7.0)
            .gap(10.0)
            .fill(p.surface_alt)
            .child(text("TIME").w(74.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("LEVEL").w(58.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("SOURCE").w(190.0).font(p.mono_sm).color(p.t.text_secondary))
            .child(text("MESSAGE").grow(1.0).font(p.mono_sm).color(p.t.text_secondary)),
    );
    for entry in &s.logs {
        table = table
            .child(el().w_full().h(1.0).fill(p.t.separator))
            .child(log_row(entry, p));
    }
    col()
        .w_full()
        .gap(10.0)
        .child(
            text("CLI & Deploy Logs (stdout envelopes and sanitized stderr)")
                .font(type_::SECTION)
                .color(p.t.text_secondary),
        )
        .child(table)
}

fn footer(s: &ConsoleState, p: &Palette) -> El {
    let dot_color = if s.has_error { p.danger } else { p.ok };
    col()
        .w_full()
        .child(el().w_full().h(1.0).fill(p.t.separator))
        .child(
            row()
                .w_full()
                .px(20.0)
                .py(8.0)
                .center_y()
                .justify_between()
                .fill(p.surface_alt)
                .child(
                    row()
                        .gap(8.0)
                        .center_y()
                        .child(el().size(7.0, 7.0).radius(4.0).fill(dot_color))
                        .child(text(&s.status_banner).font(p.mono_sm).color(p.t.text_secondary)),
                )
                .child(
                    text("Read-only · secrets stay behind c4 CLI")
                        .font(p.mono_sm)
                        .color(p.t.text_secondary),
                ),
        )
}

pub fn view(s: &ConsoleState, cx: &mut Cx<ConsoleState>) -> El {
    let p = Palette::new(cx.system_dark());
    let body = match s.tab {
        Tab::Overview => overview_view(s, &p),
        Tab::Listeners => listeners_view(s, &p),
        Tab::Callbacks => callbacks_view(s, &p),
        Tab::Payloads => payloads_view(s, &p),
        Tab::Logs => logs_view(s, &p),
    };

    col()
        .w_full()
        .h_full()
        .fill(p.t.bg)
        .child(header(s, &p))
        .child(tab_bar(s, &p))
        .child(
            col()
                .grow(1.0)
                .w_full()
                .px(20.0)
                .py(16.0)
                .child(body),
        )
        .child(footer(s, &p))
}
