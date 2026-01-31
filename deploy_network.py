#!/usr/bin/env python3
"""Deploy network.gw.lo container to rose using mkpod"""

import sys
sys.path.insert(0, '/Volumes/minihome/gwest/projects/mkpod')

import mkpod

# Configure for the 192.168.10.x network (g10 / server network)
# Containers use 200+ range: netman=201, pxe=200
mkpod.set_config(
    network="192.168.10",
    gateway="192.168.10.1",
    bridge="bridge"
)

# Fixed IP for this container (management containers use 200+ range)
CONTAINER_IP = "192.168.10.201"

# Storage configuration
mbase = "raid1/volumes"

# Container name
CONTAINER_NAME = "network.gw.lo"

def deploy():
    """Deploy the network manager container"""
    print(f"Deploying {CONTAINER_NAME}...")

    # Create mounts for persistent data (SSH key is baked into image, not mounted)
    mkpod.add_mount(
        f"{CONTAINER_NAME}.data",
        f"{mbase}/{CONTAINER_NAME}/data",
        "/data"
    )

    # Deploy container from local tarball
    mkpod.direct_pod(
        image="netman.tar",
        rootdir=CONTAINER_NAME,
        thename=CONTAINER_NAME,
        mounts=[f"{CONTAINER_NAME}.data"],
        podentrypoint="/app/netman",
        ip_address=CONTAINER_IP
    )

    print(f"Deployed {CONTAINER_NAME} at {CONTAINER_IP}")

def delete():
    """Delete the container"""
    print(f"Deleting {CONTAINER_NAME}...")
    mkpod.delete_pod(CONTAINER_NAME)
    print(f"Deleted {CONTAINER_NAME}")

def get_version():
    """Get version from git tags and commits"""
    import subprocess
    try:
        # Try git describe for tag-based version
        result = subprocess.run(['git', 'describe', '--tags', '--always'],
                              capture_output=True, text=True, check=True)
        return result.stdout.strip()
    except:
        return "dev"

def get_git_commit():
    """Get short git commit hash"""
    import subprocess
    try:
        result = subprocess.run(['git', 'rev-parse', '--short', 'HEAD'],
                              capture_output=True, text=True, check=True)
        return result.stdout.strip()
    except:
        return "unknown"

def build_and_upload():
    """Build container image and upload to rose"""
    import subprocess
    import os
    import shutil
    from datetime import datetime

    # Get version info
    version = get_version()
    git_commit = get_git_commit()
    build_date = datetime.utcnow().strftime('%Y-%m-%dT%H:%M:%SZ')

    print(f"Building version {version} (commit {git_commit})")

    # Copy SSH key for build (will be baked into image)
    ssh_key_src = os.path.expanduser('~/.ssh/id_rsa')
    ssh_key_dst = 'id_rsa'

    print("Copying SSH key for build...")
    shutil.copy(ssh_key_src, ssh_key_dst)
    os.chmod(ssh_key_dst, 0o600)

    # Build args for version injection
    ldflags = f"-X main.Version={version} -X main.GitCommit={git_commit} -X main.BuildDate={build_date}"

    try:
        print("Building container image...")
        subprocess.run([
            'podman', 'build', '--no-cache', '--arch=arm64',
            '--build-arg', f'LDFLAGS={ldflags}',
            '-t', 'netman', '.'
        ], check=True)

        print("Saving image to tarball...")
        subprocess.run(['podman', 'save', 'netman', '-o', 'netman.tar'], check=True)

        print("Uploading to rose...")
        subprocess.run(['rsync', '-av', 'netman.tar', 'admin@rose1.gw.lo:raid1/tarballs/'], check=True)

        print("Cleaning up local tarball...")
        os.remove('netman.tar')
    finally:
        # Always clean up SSH key after build
        if os.path.exists(ssh_key_dst):
            os.remove(ssh_key_dst)
            print("Cleaned up SSH key")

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
