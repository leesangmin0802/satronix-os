# 부팅 화면 이미지 슬롯 (GRUB & Plymouth 스플래시)

부트로더(GNU GRUB)와 서버 부팅 스플래시(Plymouth) 이미지를 변경하려면 아래 파일을 교체하세요.

1. **GNU GRUB 배경 이미지**: `deploy/iso/assets/grub-background.png`
   - 현재 기본 자산: `Satronix OS Developer` (`1024x768`, 8비트 비인터레이스 PNG)
   - ISO 부팅 메뉴(`/boot/grub/grub-background.png`) 및 설치 후 시스템의 `/etc/default/grub.d/60-satronix.cfg`에 반영됩니다.

2. **OS 부팅 스플래시 이미지 (Plymouth)**: `deploy/iso/assets/boot-splash.png`
   - 현재 기본 자산: `Satronix OS Developer` (`1024x768`, 8비트 비인터레이스 PNG)
   - GRUB 선택 이후 커널 및 서비스가 부팅되는 동안 `/usr/share/plymouth/themes/satronix/boot-splash.png`로 화면 중앙에 비율을 맞춰 표시됩니다.

- 권장 규격: `1024x768` 이상, 8비트 비인터레이스 PNG (`png` 형식)
