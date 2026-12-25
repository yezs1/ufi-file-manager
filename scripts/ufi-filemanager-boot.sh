#!/system/bin/sh
# UFI file manager: boot helper for rooted UFI devices.
# Listens on port 8687 and makes no changes to Samba configuration.
DIR=/data/adb/ufi-filemanager
[ -x "$DIR/ufifiled" ] || exit 0
if pidof ufifiled >/dev/null 2>&1; then exit 0; fi
umask 077
setsid "$DIR/ufifiled" --addr 0.0.0.0:8687 --smb 127.0.0.1:445 --share "F50 Pro" --base "机内存储" >>"$DIR/service.log" 2>&1 &
