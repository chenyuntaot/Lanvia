post_install() {
    enable_agent
}

post_upgrade() {
    enable_agent
}

pre_remove() {
    if [ -d /run/systemd/system ]; then
        systemctl disable --now lanvia-agent.service || :
    else
        systemctl --root=/ disable lanvia-agent.service || :
    fi
}

post_remove() {
    if [ -d /run/systemd/system ]; then
        systemctl daemon-reload || :
    fi
}
