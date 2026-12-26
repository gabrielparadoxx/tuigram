# Go strips the program itself, so there is nothing for a debug package.
%global debug_package %{nil}

Name:           tuigram
Version:        0.1.0
Release:        1%{?dist}
Summary:        Unofficial Telegram client for the terminal
# tuigram is MIT, the others are for the libraries inside the program.
License:        MIT AND Apache-2.0 AND BSD-2-Clause AND BSD-3-Clause AND ISC AND Unicode-3.0
URL:            https://github.com/gabrielparadoxx/tuigram
Source0:        %{url}/archive/v%{version}/%{name}-%{version}.tar.gz

BuildRequires:  golang >= 1.27.5
Recommends:     mpv
Recommends:     /usr/bin/ffmpeg
Recommends:     xdg-utils

%description
A mouse-friendly client for Telegram in the terminal, with video, stickers,
polls, bots and secret chats. It is an unofficial app, which uses the Telegram
API and is part of the Telegram ecosystem.

%prep
%autosetup

%build
# Go downloads the libraries here, so the build needs the internet.
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o tuigram .

%install
install -Dpm 0755 tuigram %{buildroot}%{_bindir}/tuigram

%files
%license LICENSE THIRD-PARTY-LICENSES
%doc README.md
%{_bindir}/tuigram
