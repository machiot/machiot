#!/bin/sh
# Machiot.app: start Machiot in a Terminal window, where its log shows and closing it stops Machiot.
exec osascript -e 'tell application "Terminal" to do script "exec /usr/local/bin/machiotd --desktop serve"' -e 'tell application "Terminal" to activate'
