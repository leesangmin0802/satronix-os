# GRUB 배경 이미지 슬롯

GNU GRUB 부팅 화면 배경 이미지를 바꾸려면 아래 파일을 원하는 이미지로 교체하세요.

- 파일 경로: `deploy/iso/assets/grub-background.png`
- 현재 기본 자산: `Satronix OS Developer` (`1024x768`, 8비트 비인터레이스 PNG)
- 권장 규격: `1024x768` 이상, 8비트 비인터레이스 PNG (`png` 형식)

`make iso ARCH=amd64` 또는 `make iso ARCH=arm64` 실행 시 `deploy/iso/assets/grub-background.png`가 라이브 ISO의 `/boot/grub/grub-background.png`로 포함되며, 디스크 설치 후 대상 시스템의 `/boot/grub/grub-background.png` 및 `/etc/default/grub.d/60-satronix.cfg`에도 함께 반영됩니다.
