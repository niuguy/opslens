# Deterministic first-run walkthrough. No Docker or model API is used.
Output dist/vhs/opslens-onboarding.gif
Output dist/vhs/opslens-onboarding.mp4

Set Shell "bash"
Set FontSize 18
Set Width 1200
Set Height 760
Set TypingSpeed 35ms
Set Theme "Catppuccin Mocha"
Set Padding 20
Set Framerate 30
Set WaitTimeout 30s

Hide
Type "export PATH=$PWD/dist:$PATH"
Enter
Type "scripts/vhs-demo.sh onboarding"
Enter
Wait+Screen /VHS onboarding project ready/
Type "cd /tmp/opslens-vhs/onboarding-project && clear"
Enter
Show

Type "opslens init ."
Enter
Wait+Screen /Initialized OpsLens/
Sleep 1s

Type "opslens"
Enter
Wait+Screen /New investigation/
Sleep 1s

# Show the complete, one-column slash-command palette, then select /stats.
Type "/"
Sleep 1s
Screenshot dist/vhs/opslens-command-palette.png
Down 6
Tab
Enter
Wait+Screen /Local index/
Sleep 1s

# Preview safe selection and explicitly choose local lexical-only ingestion.
Type "/ingest playbooks"
Enter
Wait+Screen /Choose ingestion mode/
Sleep 1s
Type "1"
Enter
Wait+Screen /Ingestion complete/
Sleep 2s

Type "/exit"
Enter
Sleep 1s
