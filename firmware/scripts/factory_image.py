"""PlatformIO post: script for ESP32 envs. Writes factory.bin beside firmware.bin: bootloader, partition table,
boot_app0 and the app merged into one image for offset 0, so a blank board flashes from one file (the dashboard's
USB flasher, release assets). esptool's merge_bin gets the flags `pio run -t upload` uses, so it patches the
bootloader header the same way.
"""
Import("env")  # noqa: F821  (PlatformIO injects it)


def merge(source, target, env):
    app = str(target[0])
    out = app[: -len("firmware.bin")] + "factory.bin"
    cmd = [
        env.subst("$PYTHONEXE"),
        env.PioPlatform().get_package_dir("tool-esptoolpy") + "/esptool.py",
        "--chip", env.BoardConfig().get("build.mcu", "esp32"),
        "merge_bin", "-o", out,
        "--flash_mode", env.subst("${__get_board_flash_mode(__env__)}"),
        "--flash_freq", env.subst("${__get_board_f_image(__env__)}"),
        "--flash_size", env.BoardConfig().get("upload.flash_size", "4MB"),
    ]
    for offset, image in env.get("FLASH_EXTRA_IMAGES", []):
        cmd += [offset, env.subst(image)]
    cmd += [env.subst("$ESP32_APP_OFFSET"), app]
    return env.Execute(" ".join('"%s"' % c for c in cmd))


env.AddPostAction("$BUILD_DIR/${PROGNAME}.bin", merge)  # noqa: F821
