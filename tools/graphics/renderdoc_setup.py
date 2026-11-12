"""Load Python bindings from a matching RenderDoc source build."""
import importlib
import os
from pathlib import Path
import sys


def load_renderdoc(build=None):
    if build is None and os.environ.get("RENDERDOC_BUILD"):
        build = Path(os.environ["RENDERDOC_BUILD"])
    if build is not None:
        build = Path(build).resolve()
        sys.path.insert(0, str(build / "lib"))
    return importlib.import_module("renderdoc")
