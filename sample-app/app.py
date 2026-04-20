#!/usr/bin/env python3
import os, datetime

print("=" * 50)
print("  Docksmith Demo App")
print("=" * 50)

greeting = os.environ.get("GREETING", "Hello")
target   = os.environ.get("TARGET", "World")
mode     = os.environ.get("APP_MODE", "production")

print(f"\n[ENV] GREETING  = {greeting}")
print(f"[ENV] TARGET    = {target}")
print(f"[ENV] APP_MODE  = {mode}")
print(f"\n{greeting}, {target}! Running in {mode} mode.")
print(f"\n[WORKDIR] {os.getcwd()}")

with open("/tmp/container-was-here.txt", "w") as f:
    f.write(f"Written at {datetime.datetime.now().isoformat()}\n")
print("\n[ISOLATION] Wrote /tmp/container-was-here.txt")
print("[ISOLATION] This file must NOT exist on the host after container exits.")
print("\n" + "=" * 50)
print("  Done!")
print("=" * 50)
