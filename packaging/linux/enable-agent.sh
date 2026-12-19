systemd-sysusers /usr/lib/sysusers.d/lanvia.conf
if [ -d /run/systemd/system ]; then
    systemctl daemon-reload
    systemctl enable lanvia-agent.service
    systemctl restart lanvia-agent.service
else
    systemctl --root=/ enable lanvia-agent.service
fi
