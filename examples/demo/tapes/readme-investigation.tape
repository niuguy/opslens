# Concise live investigation for the repository README.
Output docs/assets/opslens-demo.gif

Set Shell "bash"
Set FontSize 18
Set Width 1200
Set Height 760
Set TypingSpeed 20ms
Set Theme "Catppuccin Mocha"
Set Padding 20
Set Framerate 30
Set PlaybackSpeed 1.8
Set WaitTimeout 2m

Hide
Type "export PATH=$PWD/dist:$PATH"
Enter
Type "scripts/vhs-demo.sh live"
Enter
Wait+Screen /VHS live project ready/
Type "cd /tmp/opslens-vhs/live-project && clear"
Enter
Show

Type@1ms "opslens inv $(curl -fsS http://localhost:18080/investigation-prompt)"
Enter
Wait+Screen /Conclusion ready/
Sleep 1s

# Keep the recording as a session; no incident or remediation issue is created.
Type "1"
Enter
Wait+Screen /Outcome recorded/
Sleep 1s
Enter
Sleep 500ms
