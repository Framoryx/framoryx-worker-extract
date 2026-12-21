import argparse
import json
import sys
from pathlib import Path


def has_go_version(result):
    if not isinstance(result, dict) or result.get("Type") != "gobinary":
        return False
    packages = result.get("Packages")
    if not isinstance(packages, list):
        return False
    for package in packages:
        if not isinstance(package, dict) or package.get("Name") != "stdlib":
            continue
        version = package.get("Version")
        if isinstance(version, str) and version.strip().lower() not in ("", "unknown", "(devel)"):
            return True
    return False


def has_alpine_package(result, name, version):
    if not isinstance(result, dict) or result.get("Class") != "os-pkgs" or result.get("Type") != "alpine":
        return False
    packages = result.get("Packages")
    return isinstance(packages, list) and any(
        isinstance(package, dict) and package.get("Name") == name and package.get("Version") == version
        for package in packages
    )


def check_report(path, ffmpeg_version=None, busybox_version=None):
    report = json.loads(Path(path).read_text(encoding="utf-8"))
    results = report.get("Results") if isinstance(report, dict) else None
    if not isinstance(results, list) or not any(has_go_version(result) for result in results):
        raise ValueError("O scanner não reconheceu o binário Go e a versão da biblioteca padrão.")
    if ffmpeg_version is not None or busybox_version is not None:
        metadata = report.get("Metadata")
        os_info = metadata.get("OS") if isinstance(metadata, dict) else None
        if not isinstance(os_info, dict) or os_info.get("Family") != "alpine" or os_info.get("EOSL") is True:
            raise ValueError("O scanner não reconheceu uma base Alpine com suporte ativo.")
        expected = [("ffmpeg", ffmpeg_version)]
        expected += [(name, busybox_version) for name in ("busybox", "busybox-binsh", "ssl_client")]
        for name, version in expected:
            if version is not None and (not version.strip() or not any(has_alpine_package(result, name, version) for result in results)):
                raise ValueError(f"O scanner não reconheceu {name} na versão esperada.")


def main():
    parser = argparse.ArgumentParser(description="Conferir evidências dos componentes reconhecidos pelo scanner.")
    parser.add_argument("report")
    parser.add_argument("--require-ffmpeg", metavar="VERSAO")
    parser.add_argument("--require-busybox", metavar="VERSAO")
    args = parser.parse_args()
    try:
        check_report(args.report, args.require_ffmpeg, args.require_busybox)
    except (OSError, ValueError) as error:
        print(f"Verificação de evidência do scanner reprovada: {error}", file=sys.stderr)
        return 1
    print("Evidência de binário Go e versão da biblioteca padrão confirmada.")
    if args.require_ffmpeg:
        print("Base Alpine e pacote FFmpeg reconhecidos no relatório de vulnerabilidades.")
    if args.require_busybox:
        print("Pacotes BusyBox corrigidos reconhecidos no relatório de vulnerabilidades.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
