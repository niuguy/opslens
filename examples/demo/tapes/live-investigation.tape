# Opt-in live demo. Requires OPENAI_API_KEY and `make demo-up`.
Output dist/vhs/opslens-live-investigation.gif
Output dist/vhs/opslens-live-investigation.mp4

Set Shell "bash"
Set FontSize 18
Set Width 1200
Set Height 760
Set TypingSpeed 30ms
Set Theme "Catppuccin Mocha"
Set Padding 20
Set Framerate 30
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

Type "opslens inv $(curl -fsS http://localhost:18080/investigation-prompt)"
Enter
Wait+Screen /Conclusion ready/
Sleep 2s
Screenshot dist/vhs/opslens-live-conclusion.png

Type "What remains unproven?"
Enter
Wait+Screen /Conclusion ready/
Sleep 2s

# Keep the recording as a session; no incident or remediation issue is created.
Type "1"
Enter
Wait+Screen /Outcome recorded/
Sleep 2s
Enter
Sleep 1s
