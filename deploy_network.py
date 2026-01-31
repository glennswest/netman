#!/usr/bin/env python3
"""Deploy network.gw.lo container to rose using mkpod"""

import sys
sys.path.insert(0, '/Volumes/minihome/gwest/projects/mkpod')

import mkpod

# Configure for the 192.168.10.x network (g10 / server network)
mkpod.set_config(
    network="192.168.10",
    gateway="192.168.10.1",
    bridge="bridge"
)

# Storage configuration
mbase = "raid1/volumes"

# Container name
CONTAINER_NAME = "network.gw.lo"

def deploy():
    """Deploy the network manager container"""
    print(f"Deploying {CONTAINER_NAME}...")

    # Create mounts for persistent data
    mkpod.add_mount(
        f"{CONTAINER_NAME}.data",
        f"{mbase}/{CONTAINER_NAME}/data",
        "/data"
    )
    mkpod.add_mount(
        f"{CONTAINER_NAME}.root",
        f"{mbase}/{CONTAINER_NAME}/root",
        "/root"
    )

    # Deploy container from local tarball
    # First build and save: podman build -t netman . && podman save netman -o netman.tar
    # Then upload: rsync netman.tar admin@rose1.gw.lo:raid1/tarballs/
    mkpod.direct_pod(
        image="netman.tar",
        rootdir=CONTAINER_NAME,
        thename=CONTAINER_NAME,
        mounts=[f"{CONTAINER_NAME}.data", f"{CONTAINER_NAME}.root"],
        podentrypoint="/app/netman"
    )

    print(f"Deployed {CONTAINER_NAME}")

def delete():
    """Delete the container"""
    print(f"Deleting {CONTAINER_NAME}...")
    mkpod.delete_pod(CONTAINER_NAME)
    print(f"Deleted {CONTAINER_NAME}")

def build_and_upload():
    """Build container image and upload to rose"""
    import subprocess
    import os

    print("Building container image...")
    subprocess.run(['podman', 'build', '--arch=arm64', '-t', 'netman', '.'], check=True)

    print("Saving image to tarball...")
    subprocess.run(['podman', 'save', 'netman', '-o', 'netman.tar'], check=True)

    print("Uploading to rose...")
    subprocess.run(['rsync', '-av', 'netman.tar', 'admin@rose1.gw.lo:raid1/tarballs/'], check=True)

    print("Cleaning up local tarball...")
    os.remove('netman.tar')

    print("Done!")

if __name__ == "__main__":
    if len(sys.argv) < 2:
        print("Usage: deploy_network.py [deploy|delete|build|redeploy]")
        print("  build    - Build and upload container image")
        print("  deploy   - Deploy container to rose")
        print("  delete   - Delete container from rose")
        print("  redeploy - Delete, build, and deploy")
        sys.exit(1)

    cmd = sys.argv[1]

    if cmd == "build":
        build_and_upload()
    elif cmd == "deploy":
        deploy()
    elif cmd == "delete":
        delete()
    elif cmd == "redeploy":
        delete()
        build_and_upload()
        deploy()
    else:
        print(f"Unknown command: {cmd}")
        sys.exit(1)
