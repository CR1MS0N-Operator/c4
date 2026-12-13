Output docs/demo/c4-demo.gif

Require bash
Require go
Require realpath
Require seq

Set Shell bash
Set FontSize 18
Set FontFamily "JetBrains Mono"
Set Width 1120
Set Height 680
Set Padding 24
Set TypingSpeed 25ms
Set Framerate 12
Set Theme "Catppuccin Mocha"

Hide
Type "C4_DEMO_ROOT=/tmp/c4-demo bash docs/demo/prepare-demo.sh"
Enter
Wait+Screen /Demo environment ready/
Type "source /tmp/c4-demo/env.sh"
Enter
Type "clear"
Enter
Show

Type "c4 init --skip-detect"
Enter
Wait+Screen /C4 initialized/
Sleep 800ms

Type "c4 config view"
Enter
Sleep 1600ms
Ctrl+L

Type "cat ~/.c4/providers/range-c2.yaml"
Enter
Sleep 1800ms
Ctrl+L

Type "c4 deploy range-c2"
Enter
Wait+Screen /Exec provider 'range-c2' started/
Sleep 900ms

Type "c4 status range-c2"
Enter
Wait+Screen /HTTP 200/
Sleep 2000ms
Ctrl+L

Type "c4 destroy range-c2 --force"
Enter
Wait+Screen /Exec provider 'range-c2' destroyed/
Sleep 900ms
Ctrl+L

Type "c4 detect --json"
Enter
Wait+Screen /"name": "range-c2"/
Sleep 1800ms
Ctrl+L

Type "c4 status range-c2"
Enter
Wait+Screen /Stopped/
Sleep 2400ms

Hide
Type "rm -rf /tmp/c4-demo"
Enter
Sleep 300ms
