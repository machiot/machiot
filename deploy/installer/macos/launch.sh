#!/bin/sh
exec osascript -e 'tell application "Terminal" to do script "exec /usr/local/bin/machiotd --desktop serve"' -e 'tell application "Terminal" to activate'
