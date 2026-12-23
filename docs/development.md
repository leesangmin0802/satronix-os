# SatronixOS 개발 안내

개발에 필요한 작업 규칙과 프로젝트 구조는 [AGENTS.md](../AGENTS.md), 전체 개발 계획은 [PLAN.md](../PLAN.md)에 정리되어 있습니다.

## 개발 환경

Go 1.26 이상(`go.mod`의 권장 도구 체인 Go 1.27.5), Node.js 22.12 이상과 npm, Make가 필요합니다.

저장소의 최상위 디렉터리에서 다음 명령을 실행합니다.

```sh
make build
make test
```

API 및 에이전트 바이너리는 `build/satronix-api`, `build/satronix-agent`에 생성되며 웹 빌드 결과는 `web/dist/`에 생성됩니다.

### 로컬 실행

```sh
./build/satronix-api -web-root web/dist
```

API는 기본적으로 `127.0.0.1:8080`에서 실행되며 `GET /api/health`에 응답합니다. 로컬 관리자 설정은 `state/administrator.sqlite`에 저장합니다. `-state-dir` 플래그로 별도의 시험 설정 디렉터리를 지정할 수 있습니다.

브라우저에서 `http://127.0.0.1:8080`에 접속하면 API와 웹 UI를 함께 사용할 수 있습니다. macOS에서는 화면과 비특권 API를 개발하고, Linux 시스템 데이터 및 루트 에이전트 동작은 Debian 시험 VM에서 확인합니다. macOS용 에이전트 빌드는 Linux 전용 기능을 실행하지 않는 안내용 진입점입니다.

### Debian 시험 서버 배포

개발 장비에서 대상 아키텍처의 시험 패키지와 `.deb`/APT 저장소를 생성합니다. `ARCH`는 `amd64` 또는 `arm64`를 사용할 수 있으며, 기본 버전은 개발자 버전(`VERSION=0.1.0-dev`)으로 빌드됩니다. Debian 13 환경에서는 `sudo make iso ARCH=<arch>`로 UEFI 설치 ISO도 생성할 수 있습니다.

새로운 Debian 13 서버에서는 필수 시스템 패키지를 설치합니다(Docker는 웹 UI의 추천 패키지에서 선택 설치하므로 `.deb`의 `Recommends`로 분리되어 있습니다).

```sh
sudo apt-get update
sudo apt-get install btrfs-progs mdadm util-linux udev curl iproute2 \
  samba samba-vfs-modules smbclient restic smartmontools netplan.io \
  avahi-daemon libnss-mdns nftables lynis debsecan unattended-upgrades
```

Docker 서비스가 실행 중인지 확인합니다. 원격 시험 제어에는 별도의 SSH 접속 환경이 필요합니다. 설치 스크립트는 의존성을 확인하고 SatronixOS 서비스와 파일을 배포합니다.

```sh
make package ARCH=arm64
```

`build/satronix-test-arm64.tar.gz`를 Debian 13 arm64 시험 VM으로 전송한 뒤 VM 안에서 압축을 해제하고 설치합니다.

```sh
tar -xzf satronix-test-arm64.tar.gz
sudo ./satronix-test-arm64/install-test-server.sh
systemctl status satronix-api.service
```

설치 스크립트는 전용 일반 권한 계정 `satronix-api`와 systemd 서비스로 API 및 웹 UI를 실행합니다. 시험 VM의 주소와 포트 `8080`을 사용해 브라우저에서 접속합니다. `GET /api/health`는 배포용 상태 검사에 응답하며, 시스템 정보 및 패키지 API는 관리자 로그인과 초기 비밀번호 변경 후 사용할 수 있습니다. 패키지 화면은 `GET /api/packages`에서 Debian 패키지 데이터베이스의 카탈로그 관련 설치 정보를 읽습니다. 저장소 화면은 인증된 `GET /api/storage`에서 디스크, 파티션, 마운트된 파일 시스템과 RAID 배열을 조회합니다. 패키지 관리에서 Debian 저장소 검색과 설치, 외부 `.deb` 설치, 업데이트, 지정 버전 변경, 재설치 및 제거를 제공하며 작업 큐와 WebSocket으로 상태를 조회합니다. 필수 시스템 패키지의 제거 및 변경을 제한합니다. 이 배포 방식은 격리된 시험 환경에서 사용합니다.

시험 설치는 새 릴리스 디렉터리를 `/opt/satronix-os` 아래에 배포하고 `current` 심볼릭 링크를 갱신합니다. 관리자 데이터베이스와 에이전트 상태 디렉터리, 관리 볼륨 및 공유 데이터는 별도의 위치에 저장합니다. 설치 후 두 서비스의 상태 및 HTTP 헬스 체크를 확인하고, 기존 상태를 유지했는지 검사합니다.

```sh
systemctl is-active satronix-api.service satronix-agent.service
curl -fsS http://127.0.0.1:8080/api/health
```

### 코드와 상태 위치

| 영역 | 주요 코드 | 영구 상태 및 설정(시험 VM) |
|---|---|---|
| API·인증 | `cmd/api`, `internal/auth` | `/var/lib/satronix-os/administrator.sqlite` |
| 에이전트·저장소 | `cmd/agent`, `internal/storage`, `internal/volumeagent` | `/run/satronix-agent/agent.sock`, `/var/lib/satronix-agent/jobs/*.json`, `/srv/satronix/volumes` |
| 공유·사용자 | `internal/sharing` | `/var/lib/satronix-agent/sharing.sqlite`, `/etc/satronix/samba`, `/var/lib/satronix-smb` |
| 파일 관리자·SFTP | `internal/filemanager` | `/var/lib/satronix-agent/files.sqlite`, `sftp.sqlite`, 전용 SFTP 호스트 키 |
| Docker | `internal/dockeradmin` | `/var/lib/satronix-agent/docker/docker.sqlite`, `projects` |
| 패키지 관리 | `internal/packageadmin` | `/var/lib/satronix-agent/packages/packages.sqlite` |
| 데이터 백업 | `internal/backupadmin` | `/var/lib/satronix-agent/backup/backup.sqlite`, 복구 키와 외장 저장소 |
| SMART | `internal/smartadmin` | 메모리 캐시와 물리 디스크의 SMART 검사 기록 |
| 네트워크·mDNS | `internal/networkadmin` | `/var/lib/satronix-agent/network/network.sqlite`, `/etc/netplan/60-satronix.yaml`, `/etc/satronix/avahi/avahi-daemon.conf` |
| 방화벽 | `internal/firewalladmin` | `/var/lib/satronix-agent/firewall/firewall.sqlite`, `/etc/satronix/nftables/satronix.nft` |
| HTTPS·TLS | `internal/tlsadmin`, `cmd/api/tls*.go` | `/var/lib/satronix-agent/tls/tls.sqlite`, `/etc/satronix/tls/{cert.pem,key.pem,config.json}` |
| 보안 점검·업데이트 | `internal/securityadmin`, `cmd/api/security_updates.go` | `/var/lib/satronix-agent/security/security.sqlite`, `/etc/apt/apt.conf.d/60-satronix-security-updates.conf`, `/var/log/lynis-report.dat` |
| 설정 백업·초기화 | `internal/configadmin`, `cmd/api/config.go`, `cmd/agent/config_hooks_linux.go` | 9개 설정 영역 JSON+SHA-256 번들 내보내기·검증·복원, 명시적 초기화(`/var/lib/satronix-os/administrator.sqlite` 초기 상태 복원 포함) |
| 시스템·SSH·시간 | `internal/systemadmin` | `/var/lib/satronix-agent/system/system.sqlite`, `/etc/ssh/sshd_config.d/60-satronix.conf`, `/etc/systemd/timesyncd.conf.d/60-satronix.conf` |
| 웹 화면 | `web/src` | `web/dist` 빌드 결과 및 배포된 웹 자산 |

API는 일반 권한 `satronix-api` 사용자로 실행합니다. 루트 에이전트는 UID가 검증되는 전용 Unix 소켓으로 제한된 작업을 실행합니다. 비밀번호, 해시, 복구 키 및 호스트 키 파일을 공개 문서나 Git에 포함하지 않습니다.

### 저장소 조회

Debian의 `util-linux` 패키지에 포함된 `lsblk`를 일반 권한 계정으로 실행하여 명시한 JSON 항목을 읽고, `/proc/self/mountinfo` 및 Btrfs sysfs 멤버 목록으로 시스템 디스크의 물리 디스크 의존 관계를 구분합니다. 시스템 디스크를 확실히 확인할 수 없는 경우 나머지 디스크의 용도를 확인 필요로 표시합니다. 단일 디스크 Btrfs 볼륨 생성은 `satronix-agent.service`에서 처리합니다. 시험 VM에 `btrfs-progs`와 `util-linux`, systemd 및 udev가 필요합니다. API 계정 전용 Unix 소켓과 Linux 피어 UID 검증으로 통신하며, API와 에이전트 양쪽에서 시스템 디스크, 마운트 및 디스크 식별 정보를 다시 확인합니다. 빈 데이터 디스크만 허용하며 기존 파티션, 파일 시스템 및 `wipefs` 시그니처가 있는 디스크는 거부합니다. 생성 대화 상자에서 볼륨 이름과 디스크 장치 경로를 입력하여 확인합니다.

`POST /api/storage/volumes`는 비동기 작업을 생성합니다. `GET /api/storage/jobs`와 `GET /api/storage/jobs/{id}/events`를 사용하여 작업 상태를 조회하고 WebSocket으로 진행 단계를 확인할 수 있습니다. 작업 상태는 루트 전용 `/var/lib/satronix-agent/jobs`에 보존합니다. 작업 UUID를 Btrfs 파일 시스템 UUID로 사용하고 `/srv/satronix/volumes/<UUID>`(하이픈 제외)에 마운트합니다. UUID 기반 systemd 마운트 유닛으로 재부팅 후 자동 마운트합니다. 포맷 완료 후 마운트에 실패하면 기존 UUID를 검증한 후 마운트만 다시 시도할 수 있습니다.

### SMB 파일 공유

시험 VM에 Debian 패키지 `samba`, `samba-vfs-modules` 및 `smbclient`(연결 시험용)를 설치합니다. Samba는 GPL-3.0-or-later 라이선스의 Debian 시스템 패키지로 설치합니다. 별도 systemd 유닛 `satronix-smb.service`와 `/etc/satronix/samba/smb.conf`, `shares.conf`를 사용합니다. 기존 Samba 구성과 충돌하지 않도록 TCP 445의 사용 여부를 확인한 후 파일 서비스 화면에서 SMB를 활성화합니다. Debian 기본 Samba 서비스는 별도로 관리됩니다.

파일 공유 전용 사용자는 홈 디렉터리가 없고 Linux 로그인 비밀번호가 잠긴 계정으로 생성됩니다. SMB 비밀번호는 Samba의 전용 TDB passdb에 저장되며 API와 SQLite에는 평문 비밀번호를 보존하지 않습니다. SMB 3 전송 암호화 및 서명을 요구하고 게스트 접근을 차단합니다. 로그인 실패 5회 제한을 적용합니다. SMB 계정은 웹 관리자 계정과 분리됩니다.

그룹과 공유 권한은 에이전트의 SQLite 데이터베이스 `/var/lib/satronix-agent/sharing.sqlite`에 보존됩니다. 사용자 및 그룹의 읽기 전용·읽기/쓰기 권한을 SMB의 사용자 목록으로 확장하며, 읽기/쓰기가 우선합니다. 변경 사항을 저장하기 전에 `testparm`으로 설정을 확인하고, 기존 SMB 연결을 종료하여 권한을 다시 적용합니다. 외부에서 관리 설정 파일을 수정하면 변경된 파일 및 차이 정보를 표시하며 적용을 중단합니다.

공유 폴더는 생성 완료한 관리형 Btrfs 볼륨의 `shares/<UUID>`에 위치합니다. 휴지통은 Samba `recycle` 모듈을 통해 공유 폴더의 `.recycle/<사용자>`에 파일을 보관합니다. 공유 해제는 데이터를 유지하며 SMB 게시를 중지하고, 복원은 기존 경로를 다시 게시합니다. 사용자 삭제는 파일 소유권과 UID 재사용을 고려하여 계정을 잠그고 공유 접근 권한을 제거합니다.

### 웹 파일 관리자

파일 서비스 설정에서 웹 파일 관리자를 활성화하면 관리 메뉴의 파일 관리자에서 현재 게시 중인 공유 폴더를 탐색할 수 있습니다. 기본 상태는 꺼짐이며 `/var/lib/satronix-agent/files.sqlite`에 상태를 보존합니다. 웹 관리자가 초기 비밀번호 변경을 완료하고 파일 관리자를 활성화해야 합니다. 웹 관리자는 활성 관리형 공유 폴더 전체에 접근합니다. 활성화 이후 파일 공유 계정으로 로그인하면 파일 관리자 전용 화면을 제공하며, 사용자·그룹의 읽기 및 쓰기 권한을 매 요청에서 확인합니다. 기존 파일 공유 계정은 비밀번호를 다시 설정하면 Argon2id 인증 정보를 생성합니다. 비밀번호 변경 또는 계정 비활성화 후 이전 인증 정보로 파일에 접근할 수 없습니다.

`/api/files`의 조회 및 설정, 목록, 폴더 생성, 이동·이름 변경, 삭제, 업로드, 다운로드, 미리보기 요청은 기존의 UID가 제한된 Unix 소켓으로 전달합니다. 에이전트는 매 요청에서 공유 ID와 Btrfs 볼륨 마운트를 확인합니다. 공유 폴더의 디렉터리 파일 디스크립터를 기준으로 Linux `openat2`의 경로 해석 제한을 사용해 상위 경로, 심볼릭 링크, 중첩 마운트, 특수 파일과 다중 하드 링크 접근을 제한합니다. 공유 해제된 폴더와 미등록 볼륨은 접근할 수 없습니다.

파일은 HTTP 스트리밍으로 전송하고 브라우저에서 업로드 진행률을 표시합니다. 업로드는 Btrfs의 익명 임시 파일에 기록하고 전송 완료 후 파일을 원자적으로 게시합니다. 기존 파일과 같은 이름은 거부합니다. 동일 Btrfs 볼륨의 쓰기 권한이 있는 공유 폴더 간 이동 및 이름 변경을 지원하며, 디렉터리 선택 화면을 제공합니다. 휴지통 옵션이 켜진 공유 폴더는 삭제 시 `.recycle/web-<시간>-<UUID>` 밑으로 이동하며, 파일 관리자에서 원하는 폴더로 이동해 복구할 수 있습니다. 휴지통 내부 및 휴지통을 사용하지 않는 공유에서는 파일과 빈 폴더를 이름 확인 후 영구 삭제할 수 있습니다. 미리보기는 UTF-8 텍스트(최대 1 MiB) 및 PNG, JPEG, GIF, WebP 이미지(최대 8 MiB)를 지원합니다. 다운로드는 브라우저의 범위 요청을 지원합니다. 파일 서비스의 SFTP는 별도 TCP 2222 포트와 저장된 SSH 호스트 키를 사용합니다. 파일 공유 계정 인증 및 동일한 권한 확인을 수행하며 시스템 SSH의 셸·포워딩에는 연결하지 않습니다. 기본 상태는 비활성입니다. 공유 폴더 영구 삭제는 먼저 게시를 중지한 뒤 데이터를 삭제하는 비동기 작업으로 처리합니다.

### SFTP 및 패키지 관리

SFTP는 `github.com/pkg/sftp`(BSD-2-Clause)와 `golang.org/x/crypto/ssh`를 사용합니다. 사용자·그룹 권한이 반영된 가상 공유 폴더 목록을 제공하며, 시스템 SSH 설정은 독립적으로 유지합니다. 외부 `.deb` 패키지는 사용자가 신뢰한 파일만 설치해야 합니다. 패키지 작업은 root 에이전트가 검증한 인자를 사용하여 임시 systemd 유닛으로 실행하며, dpkg 의존성 검사를 수행하며 설치·업데이트·버전 변경 작업에는 APT의 제거 금지 옵션을 적용합니다. 제거는 별도의 명시적 작업이며 필수 시스템 패키지는 보호합니다.

### Docker 관리

Debian 13 시험 서버에는 `docker.io`, `docker-cli`, `docker-compose` 패키지를 설치하고 Docker 서비스를 실행합니다. API 계정은 Docker 소켓 권한을 부여받지 않으며, root 에이전트가 지정된 Docker 명령을 통해 컨테이너 조회, 시작·중지·재시작·삭제 및 최근 로그를 처리합니다. 삭제는 중지된 컨테이너의 이름을 확인한 후 수행하며 데이터 볼륨은 유지됩니다.

웹 UI의 Docker 메뉴에서 Compose 프로젝트 이름과 YAML을 입력합니다. 서비스 이미지, 명령, 명시적 환경 변수, 포트 매핑, 이름 있는 볼륨, 관리형 공유 폴더 경로, 재시작 정책 및 서비스 의존 순서를 지원합니다. 호스트 시스템 경로, Docker 소켓 마운트, 호스트 네트워크, 권한 상승, 빌드와 외부 설정 파일을 거부합니다. Compose 파일은 에이전트의 루트 전용 상태 디렉터리 `/var/lib/satronix-agent/docker/projects`에 저장하며 SQLite에서 프로젝트와 작업 상태를 관리합니다. 변경된 파일은 SHA-256 검증으로 확인하고 실행을 중단합니다. 배포는 이미지 다운로드와 컨테이너 실행을 작업 큐로 처리하며 WebSocket과 HTTP 상태 조회로 진행 단계를 제공합니다. 프로젝트 배포 중지는 컨테이너와 네트워크를 제거하고 이름 있는 볼륨을 유지합니다.

### 외장 디스크 데이터 백업

Debian 패키지 `restic`(BSD-2-Clause)을 설치합니다. 데이터 백업은 기본 비활성이며, 업데이트 및 백업 메뉴의 데이터 백업에서 활성화합니다. 기존 관리형 데이터 볼륨과 시스템 디스크를 보호하고, 사용 중이지 않은 단일 디스크의 Btrfs·ext4 파일 시스템 또는 빈 디스크를 선택할 수 있습니다. 빈 디스크는 명시적인 장치 경로 확인 후 Btrfs를 생성합니다. 등록된 백업 디스크는 파일 시스템 UUID로 식별하며 각 작업 동안만 에이전트의 전용 마운트 네임스페이스에 마운트합니다. 디스크의 `satronix-backup` 디렉터리에 암호화된 Restic 저장소를 만들고, 기존 데이터 및 저장소를 덮어쓰지 않습니다.

백업 저장소의 복구 키는 서버의 root 전용 `/var/lib/satronix-agent/backup/<ID>.key`에 기록합니다. 관리 화면에서 복구 키 파일을 별도로 보관하고, 새 서버에서 기존 디스크를 연결할 때 이 키를 입력합니다. 백업 작업을 삭제하고 저장소 등록을 해제하면 서버에 저장된 복구 키와 등록 정보가 제거되며 외장 디스크의 백업 데이터는 유지됩니다. 백업 설정, 예약 및 작업 기록은 `/var/lib/satronix-agent/backup/backup.sqlite`에 저장합니다. 예약은 서버 현지 시간대의 매일 또는 매주 실행을 지원하며, 백업 비활성화 상태에서는 새 작업을 시작하지 않습니다. 실행 중인 작업은 안전하게 종료됩니다. 디스크가 없으면 작업 실패를 기록하고 다음 예약 및 수동 실행으로 재시도합니다.

공유 폴더를 선택하면 관리형 Btrfs 볼륨의 임시 읽기 전용 스냅샷에서 Restic 증분 백업을 수행합니다. 별도의 하위 볼륨이나 중첩 마운트가 들어 있는 공유 폴더는 일부 내용을 빠뜨리지 않도록 백업을 중단합니다. 모든 파일을 성공적으로 읽은 백업에만 완료 태그를 기록합니다. 복원은 선택한 시점의 전체 공유 폴더를 임시 디렉터리에 복원하고 검증을 마친 뒤, 대상 공유 폴더의 새 디렉터리로 원자적으로 이동합니다. 이름이 겹치면 기존 파일은 보존합니다. 무결성 검사는 Restic `check --read-data`를 사용하며, 긴 작업은 작업 큐 및 WebSocket으로 상태와 진행률을 제공합니다. 원본 경로는 관리형 Btrfs 공유 폴더에 한정됩니다.

### 관리자 인증

초기 웹 관리자 ID와 비밀번호는 각각 `admin`입니다. 첫 로그인에서 새로운 비밀번호(15자 이상 128자 이하)를 설정해야 관리 화면과 관리 API를 사용할 수 있습니다. 초기 변경은 `POST /api/auth/initial-password`에서만 허용하며, 완료 상태는 SQLite에 저장합니다. 이후 일반 비밀번호 변경은 `POST /api/auth/password`에서 처리하고 초기 변경 API는 재부팅이나 업데이트 이후에도 접근을 거부합니다. 시스템 재설정 기능이 추가되면 초기화 과정에서만 초기 변경 상태를 복원합니다. 비밀번호는 무작위 솔트와 Argon2id 해시로 저장됩니다. 시험 서버의 영구 설정은 systemd의 전용 상태 디렉터리 `/var/lib/satronix-os`에 저장되고 새 버전 설치와 재부팅 후에도 보존됩니다. 로그인 5회 실패 시 60초간 차단하며, 세션은 최대 12시간 또는 30분간 요청이 없는 경우 만료됩니다. 비밀번호 변경 시 이전 세션은 모두 무효화됩니다. 웹 관리자 인증은 관리 API에 적용되며, 파일 공유 계정은 별도의 자격 증명 및 권한으로 파일 관리자·SFTP·SMB를 사용합니다. 파일 계정은 관리자 전용 API에 접근할 수 없습니다. 개발용 HTTP 접속은 격리된 내부 시험망에서 사용합니다.

### 프런트엔드 설정

- [Coss UI Neutral 테마](https://coss.com/ui/docs/styling), Base UI 프리미티브와 Tailwind CSS를 사용합니다. 공통 버튼, 카드, 표, 입력, 선택, 체크박스, 스위치, 라디오, 다이얼로그, 알림, 빈 화면과 진행률 컴포넌트를 `web/src/components/ui`에서 관리합니다. 검정 사이드바, 한국어 및 기존 자동 확장 동작을 유지하며 Inter 및 Geist Mono 글꼴을 로컬에 포함합니다. `web/components.json`의 `@coss` 레지스트리와 `@/` 경로 별칭으로 추가 컴포넌트도 같은 구조에 설치할 수 있습니다.
- 메모리 용량은 MB, 저장소와 드라이브 용량은 GB로 고정합니다. 1 MB는 1,000,000바이트, 1 GB는 1,000,000,000바이트입니다.
- 로고 이미지는 `web/public/brand/`에 추가하며 `web/src/brand.ts`의 `brandLogoUrl`에서 지정합니다. 현재 임시 로고 이미지를 사용합니다. 데스크톱은 사이드바 마우스 호버 전환을 제공하며, 터치·키보드 환경에서는 로고가 사이드바 확장 버튼으로 동작합니다.

### RAID 구성 및 디스크 교체

Debian의 `mdadm` 패키지(GPL-2.0-or-later)를 별도 시스템 도구로 사용합니다. RAID 1(2개), RAID 5(3개 이상), RAID 6(4개 이상) 배열을 mdadm 메타데이터 1.2로 생성하고 그 위에 단일 Btrfs 파일 시스템을 만듭니다. 선택한 디스크는 API 및 루트 에이전트에서 다시 확인하며, 기존 파티션·파일 시스템·RAID 시그니처·마운트가 없는 데이터 디스크만 허용합니다. 기존 시스템 및 관리 볼륨은 보호됩니다.

저장소의 RAID 관리에서 배열 이름, 레벨, 디스크를 선택한 후 배열 이름으로 확인합니다. 생성된 Btrfs 볼륨은 일반 볼륨, 공유 폴더, 파일 관리자 및 데이터 백업에서 사용할 수 있습니다. 디스크 교체는 고장 또는 누락된 구성원을 복구하는 기능이며, 배열이 복구 가능한 성능 저하 상태이고 별도 재구축이 실행되지 않을 때 빈 교체 디스크를 추가합니다. RAID5는 1개, RAID6는 2개까지의 고장을 허용하며 두 디스크가 누락된 RAID6도 순서대로 교체할 수 있습니다. 새 디스크는 기존 구성의 최소 물리 디스크 용량 이상이어야 합니다.

`POST /api/storage/raid`와 `POST /api/storage/raid/repair`는 기존 저장소 작업 큐를 사용하며 작업 기록과 WebSocket은 `/api/storage/jobs`를 사용합니다. `GET /api/storage/raid`는 등록된 관리 배열을 조회하며, 커널 sysfs를 통해 배열 상태, 멤버 슬롯, 재구축 진행률을 표시합니다. mdadm 메타데이터 UUID와 Btrfs UUID를 확인하고 커널 장치 이름이 변경되어도 관리 볼륨을 식별합니다. 시스템의 mdadm/udev 자동 조립 및 기존 UUID 기반 systemd 마운트 유닛을 활용합니다. 중단된 작업은 자동으로 포맷을 반복하지 않습니다.

### SMART 디스크 건강 검사

Debian의 `smartmontools` 패키지(GPL-2.0-or-later)를 별도 시스템 도구로 설치합니다. 루트 에이전트가 약 30초 주기로 물리 디스크의 SMART 조회를 시작하고 최근 결과를 캐시에 보관합니다. 디스크 수와 명령 응답 시간에 따라 조회 주기가 길어질 수 있습니다. 자동 조회는 ATA·SCSI에서 절전 상태를 확인할 수 있는 장치에 대해 `smartctl -n standby`를 사용합니다. 수동 상태 조회나 명시적으로 요청한 검사는 디스크를 깨울 수 있습니다.

디스크 관리에서 SMART 상태, 온도, 사용 시간, 전원 인가 횟수, ATA 섹터 오류 또는 NVMe 미디어 오류와 소모율 등 장치가 제공하는 항목을 확인합니다. 장치의 SMART 건강 실패와 중요 경고를 구분하고 대시보드에 주의 및 교체 안내를 표시합니다. 정보가 없거나 SMART를 지원하지 않는 디스크는 확인된 정상 상태와 구분합니다.

`GET /api/storage/smart`는 최근 확인된 상태를 반환합니다. `POST /api/storage/smart/actions`는 상태 조회, 짧은 자가 검사, 정밀 자가 검사, 검사 중지 요청을 큐에 추가합니다. 검사 명령은 대상 물리 디스크를 API와 에이전트에서 다시 식별하고 장치 경로를 확인한 뒤 실행합니다. 검사는 장치 자체의 비파괴적 백그라운드 검사이며, 장치가 제공하는 진행률과 검사 이력을 조회합니다. `GET /api/storage/smart/events`의 WebSocket으로 갱신된 검사 상태를 전달합니다. 관리 설정이나 포맷을 변경하지 않으며, 장치가 자가 검사를 지원하는 것으로 확인되어야 검사 명령을 실행할 수 있습니다.

가상 VirtIO 디스크는 SMART 미지원으로 표시됩니다. QEMU NVMe 장치는 SMART 건강 상태와 온도를 실제로 조회할 수 있으며, 자가 검사 지원 여부는 가상 장치의 기능에 따라 다릅니다. 시험 VM에서는 실제 NVMe 건강·온도 조회 및 미지원 검사 명령의 거부를 확인했으며, 자가 검사 실행·중지는 가짜 백엔드의 단위 테스트로 검증했습니다. 물리 장치의 자가 검사 시험은 최종 검증에서 진행합니다.

### 네트워크 설정, 자동 복구 및 장치 찾기

Debian 시스템 패키지 `netplan.io`, `avahi-daemon`(LGPL-2.1-or-later) 및 `libnss-mdns`(LGPL-2.1-or-later)를 사용합니다. 루프백 및 `docker0` 등 가상 브리지를 제외한 물리 유선 인터페이스를 관리하며, 기존의 `/etc/netplan/50-cloud-init.yaml` 및 `/etc/avahi/avahi-daemon.conf` 원본은 수정하지 않습니다. 웹 UI 설정은 별도의 `/etc/netplan/60-satronix.yaml`과 `/etc/satronix/avahi/avahi-daemon.conf`(systemd drop-in 연결)에 기록하며, 외부에서 수정된 경우 차이를 표시하고 덮어쓰기를 중단합니다.

인터페이스 설정(DHCP 또는 고정 IPv4)을 적용할 때는 먼저 `netplan generate`로 검증한 뒤 비동기 `netplan apply`를 실행하고, 90초 확정 타이머를 시작합니다. 제한 시간 내에 `변경 유지 확정` 요청이 없으면 루트 에이전트가 이전 설정을 자동 복원해 연결 단절을 방지하며, 에이전트 재시작 시에도 미확정 만료 상태를 복구합니다. Avahi mDNS를 통해 `satronix.local`(사용자 변경 가능) 주소로 장치에 접속할 수 있습니다.

### 방화벽 (nftables)

Debian 시스템 패키지 `nftables`(GPL-2.0-only)를 사용합니다. `flush ruleset`을 실행하지 않고 전용 테이블 `table inet satronix_firewall`을 `/etc/satronix/nftables/satronix.nft`에서 원자적으로 교체하므로 Docker의 `iptables`/`nf_tables` 체인 및 기존 `/etc/nftables.conf`를 보존합니다. 부팅 시에는 `satronix-firewall.service`가 활성 규칙을 복원하며, 관리 파일이 외부에서 수정되면 차이를 표시하고 덮어쓰기를 중단합니다.

활성화 시 기본 `input` 정책을 `drop`으로 전환하고, 웹 관리 UI(`8080/tcp`), SSH(`22/tcp`, 선택 가능), 켜진 서비스(SMB `445/tcp`, SFTP `2222/tcp`, HTTPS, ACME HTTP `80/tcp`, mDNS `5353/udp`), 필수 ICMP/DHCP 및 사용자 정의 허용 규칙만 열어 둡니다. 정책 변경에는 90초 확정 및 자동 복구 타이머가 동작합니다.

### HTTPS와 Let's Encrypt

Go 표준 `crypto/tls`와 기존 의존성 `golang.org/x/crypto/acme`(BSD-3-Clause)을 사용해 별도 리버스 프록시 없이 내장 HTTPS 및 ACME HTTP-01 인증서 발급·갱신을 제공합니다. 일반 권한 `satronix-api`는 systemd `CAP_NET_BIND_SERVICE` 최소 권한만으로 HTTPS 포트(기본 `443` 또는 `1024~65535`)와 ACME/리디렉션용 HTTP `80` 포트를 바인딩하며, `/etc/satronix/tls/key.pem`은 `0640 root:satronix-api` 권한으로 보호합니다.

기본 출시 상태는 HTTPS와 Let's Encrypt 자동 발급 모두 꺼짐입니다. 자체 서명 인증서 생성, PEM 인증서·개인 키 등록, Let's Encrypt(스테이징·운영, 만료 30일 전 자동 갱신)를 지원하며, HTTPS·리디렉션 정책 변경에는 90초 자동 복구 타이머가 동작하고 관리 파일이 외부에서 수정되면 덮어쓰기를 중단합니다.

### 보안 점검 및 자동 보안 업데이트

Debian 시스템 패키지 `lynis`(GPL-3+), `debsecan`(GPL-2+), `unattended-upgrades`(GPL-2+)를 별도 도구로 실행합니다. 에이전트의 `ProtectSystem=strict` 네임스페이스를 유지한 채 `systemd-run` 일회성 유닛으로 `lynis audit system`, `apt-get update`, `unattended-upgrade -v`를 실행합니다.

자동 보안 업데이트 정책은 Debian 기본 `20auto-upgrades`·`50unattended-upgrades`를 건드리지 않고 `/etc/apt/apt.conf.d/60-satronix-security-updates.conf`에 기록하며, 외부에서 수정되면 차이를 표시하고 덮어쓰기를 중단합니다. `/var/run/reboot-required`가 감지되면 대시보드와 업데이트 화면에서 재부팅 필요 알림과 원인 패키지를 표시하고 확인 후 재부팅을 실행합니다.

### 시스템 설정 백업·복원 및 초기화

`internal/configadmin`은 네트워크·방화벽·HTTPS/ACME·SSH/시간·자동 보안 업데이트·공유/SMB·웹 파일 관리자/SFTP·Docker Compose·백업 정책을 `satronix-config-v1` JSON + SHA-256 체크섬 번들로 내보내고 검증 후 선택한 섹션만 복원합니다. 관리자 비밀번호 해시, TLS/SFTP 개인 키, Restic 복구 키 및 공유 계정 비밀번호는 내보내기 파일에서 제외합니다.

명시적 시스템 초기화(`POST /api/system/reset`)는 확인 문구(`INITIALIZE` 또는 호스트명)를 검증한 뒤 방화벽·HTTPS·네트워크 추가 설정·공유/Docker/백업 관리 상태를 초기화하고, `auth.Service.ResetToInitial()`을 호출해 관리자 계정을 기본 `admin/admin`(`must_change=1`)으로 복원하며 모든 웹 세션을 종료합니다. Debian OS, `/srv/satronix/volumes` 데이터 볼륨 파일 및 기본 SSH·cloud-init 네트워크는 보존합니다.

### 초기 설정 마법사

신규 설치 또는 시스템 초기화 이후 첫 로그인 시 4단계 마법사(`1. 관리자 계정 비밀번호 변경` → `2. 장치 이름 및 .local 주소` → `3. 시간대·NTP` → `4. Btrfs 저장 공간 구성`)를 제공합니다. `administrator.sqlite`의 `setup_completed` 컬럼으로 완료 상태를 보존하며, 1단계 비밀번호 변경 전에는 기존과 동일하게 모든 일반 관리 API 및 `/api/auth/setup-complete` 접근을 차단합니다. 기존에 비밀번호 변경을 마친 VM(`must_change=0`)을 업그레이드하면 마이그레이션 시 `setup_completed=1`로 자동 전환됩니다.

### 설치 ISO, 부팅 점검 및 콘솔 잠금

`deploy/deb/control.in`에는 `systemd-timesyncd`(LGPL-2.1-or-later)와 `tzdata`(Public Domain 계열)를 필수 의존성으로 포함해 `--apt-recommends false` 기반 최소 ISO에서도 초기 마법사의 시간대·NTP 설정이 즉시 동작하도록 했습니다. `deploy/iso/satronix-installer-tui.py`는 한국어 `fbterm`(`DejaVu Sans Mono,Unifont`, `8x16`) 환경에서 디스크 선택·GPT UEFI 파티션·squashfs 복사를 수행하고 `/etc/netplan/10-satronix-dhcp.yaml`(`en*`/`eth*` 분리 매칭), `/etc/issue`(`\4` IPv4 표시), GRUB 배경(`grub-background.png`) 및 Plymouth 스플래시(`boot-splash.png`)를 구성합니다.

부팅 후 `tty1`에서는 상단 `HELLO! SATRONIX OS` 아스키 아트와 함께 `satronix-boot-check`가 하드웨어(CPU·RAM·저장소/EFI·SMART/RAID/볼륨·네트워크) 및 소프트웨어(OS/도구·데몬/API·방화벽/TLS/SSH/NTP) 8종을 점검하고 실제 LAN 접속 IPv4를 표시합니다. 10초 내 키 입력이 없으면 보안을 위해 화면을 끄고 이후 키 입력 시 접속 IP 배너와 함께 `/bin/login`으로 전환합니다.

## 의존성 라이선스

전체 웹 의존성 및 버전은 [`web/package-lock.json`](../web/package-lock.json)에 기록합니다. 배포되는 UI의 의존성 라이선스는 [`web/public/licenses/dependencies.txt`](../web/public/licenses/dependencies.txt)에 포함합니다.

- [Coss UI](https://github.com/cosscom/ui) — MIT. 사용한 컴포넌트의 라이선스 전문은 [`web/public/licenses/coss-ui.txt`](../web/public/licenses/coss-ui.txt)에 포함합니다.
- React, React DOM, React 타입 정의, Base UI, clsx, tailwind-merge, Tailwind CSS, Vite — MIT
- TypeScript, class-variance-authority — Apache-2.0
- Lucide React — ISC
- 웹 빌드 도구의 전이 의존성 — MIT, Apache-2.0, MPL-2.0(lightningcss), ISC, BSD-3-Clause, 0BSD, BlueOak-1.0.0

[Mosaic](https://cruip.com/demos/mosaic/)은 레이아웃 설계 참고용입니다. 해당 템플릿의 소스 코드와 디자인 자산은 프로젝트에 포함하지 않습니다.

Compose YAML 파싱 라이브러리 `go.yaml.in/yaml/v3`는 MIT 및 Apache-2.0 라이선스 고지를 제공합니다. Inter 및 Geist Mono 폰트는 SIL Open Font License 1.1, tw-animate-css는 MIT이며 웹 빌드의 라이선스 고지에 포함합니다.

볼륨 작업 WebSocket은 `github.com/coder/websocket`(MIT)을 사용합니다. Go API의 관리자 인증에는 `golang.org/x/crypto`(BSD-3-Clause), SQLite 설정 저장에는 `modernc.org/sqlite`(BSD-3-Clause, SQLite는 퍼블릭 도메인)를 사용합니다. 컴파일되는 의존성의 MIT, BSD 및 관련 제3자 라이선스 고지는 [`deploy/licenses/backend-dependencies.txt`](../deploy/licenses/backend-dependencies.txt)에 포함하며, 배포 패키지에도 함께 제공합니다.


## 현재 검증 범위와 후속 개발

[PLAN.md의 진행 현황](../PLAN.md#11-현재-개발-진행-현황)에 1~19단계의 상태, 기준 커밋과 남은 시험을 정리했습니다. **18단계(설치 ISO 및 APT 패키지)**까지 완료했고 `make test`, `arm64`·`amd64` `.deb`/APT 저장소, `arm64`·`amd64` `live-build` UEFI ISO 빌드 및 ARM64 ISO 실부팅·초기 설정 마법사 완주를 확인했습니다.

남은 **19단계(첫 출시 최종 시험)** 항목은 실제 `amd64` 물리 장비 설치·부팅 및 다중 NIC/외장 ext4/공인 도메인 ACME 등 실환경 회귀 시험입니다.
