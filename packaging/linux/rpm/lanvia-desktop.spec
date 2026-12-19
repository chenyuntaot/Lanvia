%global debug_package %{nil}
%global __requires_exclude_from ^/usr/bin/lanvia(-desktop)?$
Name: lanvia-desktop
Version: %{lanvia_version}
Release: 1
Summary: Lanvia desktop client and network service
License: Unspecified
Requires: systemd
Requires: /usr/bin/pkexec
Requires: /usr/sbin/ip
Requires: ca-certificates
Requires: libgtk-4.so.1()(64bit)
Requires: libwebkitgtk-6.0.so.4()(64bit)

%description
Graphical client and background service for the Lanvia private network.

%install
mkdir -p "%{buildroot}"
cp -a "%{lanvia_payload}/usr" "%{buildroot}/"

%post
%{expand:%(cat "%{lanvia_hooks}/enable-agent.sh")}

%preun
if [ "$1" -eq 0 ]; then
    if [ -d /run/systemd/system ]; then
        systemctl disable --now lanvia-agent.service || :
    else
        systemctl --root=/ disable lanvia-agent.service || :
    fi
fi

%postun
if [ "$1" -eq 0 ] && [ -d /run/systemd/system ]; then
    systemctl daemon-reload || :
fi

%files
/usr/bin/lanvia
/usr/bin/lanvia-desktop
/usr/lib/sysusers.d/lanvia.conf
/usr/lib/systemd/system/lanvia-agent.service
/usr/lib/systemd/system/lanvia-agent.service.d/desktop.conf
/usr/share/applications/app.abilo.desktop.desktop
/usr/share/polkit-1/actions/app.abilo.desktop.policy
/usr/share/icons/hicolor/256x256/apps/app.abilo.desktop.png
