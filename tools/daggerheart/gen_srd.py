#!/usr/bin/env python3
"""Generate internal/common/daggerheart/data/*.yaml from the Daggerheart SRD.

The SRD is Public Game Content under the Darrington Press Community Gaming
License (https://darringtonpress.com/license/). Download the SRD pdf from
https://www.daggerheart.com/srd/ and run, from the repository root:

    python3 -I tools/daggerheart/gen_srd.py path/to/DH-SRD.pdf

Needs poppler's pdftotext. Writes classes.yaml, cards.yaml, heritage.yaml,
equipment.yaml, adversaries.yaml and environments.yaml; never edit those by
hand, change the parser and run this again.
"""
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
PARSERS = ["parse_classes.py", "parse_gear.py", "parse_gm.py"]


def main():
    if len(sys.argv) < 2:
        print(__doc__, file=sys.stderr)
        sys.exit(2)
    pdf = sys.argv[1]
    out = sys.argv[2] if len(sys.argv) > 2 else os.path.join(
        HERE, "..", "..", "internal", "common", "daggerheart", "data")
    os.makedirs(out, exist_ok=True)
    for name in PARSERS:
        print(name, file=sys.stderr)
        subprocess.run([sys.executable, "-I", os.path.join(HERE, name), pdf, out], check=True)


if __name__ == "__main__":
    main()
