"""Disposable synthetic Linux checks only; never launches the application gateway."""
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

ROOT = Path(__file__).resolve().parents[3]
IMAGE = "python:3.12-alpine"

def command(*args, **kwargs):
    return subprocess.check_output(args, text=True, **kwargs).strip()

def cleanup(containers, networks):
    failures = []
    for arguments in (["docker", "rm", "-f", container] for container in reversed(containers)):
        try:
            subprocess.run(arguments, stdout=subprocess.DEVNULL, check=True)
        except (OSError, subprocess.SubprocessError) as error:
            failures.append(error)
    for arguments in (["docker", "network", "rm", network] for network in reversed(networks)):
        try:
            subprocess.run(arguments, stdout=subprocess.DEVNULL, check=True)
        except (OSError, subprocess.SubprocessError) as error:
            failures.append(error)
    if failures:
        raise ExceptionGroup("processing fixture cleanup failed", failures)


def run():
    image = command("docker", "image", "inspect", IMAGE, "--format", "{{.Id}}")
    architecture = command("docker", "image", "inspect", IMAGE, "--format", "{{.Architecture}}")
    prefix = "phi-fixture-" + uuid.uuid4().hex[:10]
    containers, networks = [], []
    evidence = {"image": image, "status": "synthetic-complete"}
    with tempfile.TemporaryDirectory(prefix="phi-synthetic-") as temporary:
        base = Path(temporary)
        for name in ("access", "control", "source", "public", "phi"):
            (base / name).mkdir(mode=0o700)
        (base / "source/input.txt").write_text("SYNTHETIC_ONLY")
        (base / "public/public-only").write_text("PUBLIC_SYNTHETIC")
        (base / "phi/phi-only").write_text("PHI_SYNTHETIC")
        binary = base / "access-client"
        subprocess.run(["go", "build", "-o", str(binary), "./deploy/processing/fixture/access.go"], cwd=ROOT, env={**os.environ,"GOOS":"linux","GOARCH":architecture,"CGO_ENABLED":"0","GOPROXY":"off","GOSUMDB":"off"}, check=True)
        worker = base / "worker"
        worker.write_text("#!/bin/sh\ncat >/dev/null\ntouch /state/started\nif [ -f /state/slow ]; then exec sleep 30; fi\nprintf SYNTHETIC_SENSITIVE_RESULT\n")
        worker.chmod(0o700)
        script = ROOT / "deploy/processing/fixture/peer.py"
        existing = command("docker", "network", "ls", "-q").splitlines()
        occupied = [ipaddress.ip_network(entry["Subnet"]) for net in json.loads(command("docker", "network", "inspect", *existing)) for entry in (net.get("IPAM", {}).get("Config") or []) if entry.get("Subnet")]
        candidates = iter(subnet for subnet in ipaddress.ip_network("172.29.0.0/16").subnets(new_prefix=29) if not any(subnet.overlaps(used) for used in occupied if used.version == 4))
        def network(label):
            name = prefix + "-" + label
            command("docker", "network", "create", "--internal", "--subnet", str(next(candidates)), "-o", "com.docker.network.bridge.gateway_mode_ipv4=isolated", name)
            networks.append(name)
            return name
        def start(label, net, mounts, args):
            name = prefix + "-" + label
            options = ["docker","run","-d","--pull=never","--name",name,"--network",net,"--read-only","--cap-drop=ALL","--security-opt=no-new-privileges","--user",f"{os.getuid()}:{os.getgid()}","--pids-limit=32","--memory=128m","--tmpfs","/tmp:rw,noexec,nosuid,size=8m"]
            for source, target, readonly in mounts:
                options += ["--mount", f"type=bind,src={source},dst={target}" + (",readonly" if readonly else "")]
            command(*options, image, *args)
            containers.append(name)
            return name
        def execute(container, *args):
            return command("docker","exec",container,*args)
        try:
            modelnet, sourcenet, statusnet, othernet = [network(label) for label in ("model","source","status","unrelated")]
            common = [(script,"/fixture/peer.py",True)]
            model = start("model",modelnet,common,["python","/fixture/peer.py","model"])
            source = start("source",sourcenet,common,["python","/fixture/peer.py","source"])
            status = start("status",statusnet,common,["python","/fixture/peer.py","status"])
            unrelated = start("unrelated",othernet,common,["python","/fixture/peer.py","listeners"])
            verifier = start("verifier","none",common+[(base/"access","/access",False),(base/"control","/control",True),(base/"source","/source",False)],["python","/fixture/peer.py","verifier"])
            phi = start("processor",modelnet,[(binary,"/fixture/access",True),(worker,"/fixture/worker",True),(base/"access","/access",True),(base/"phi","/state",False)],["python","-c","import time;time.sleep(300)"])
            command("docker","network","connect",sourcenet,phi)
            public = start("public",statusnet,[(base/"public","/state",False)],["python","-c","import time;time.sleep(300)"])
            def address(container, net):
                return json.loads(command("docker","inspect",container))[0]["NetworkSettings"]["Networks"][net]["IPAddress"]
            modelip, sourceip, statusip, otherip = address(model,modelnet), address(source,sourcenet), address(status,statusnet), address(unrelated,othernet)
            for attempt in range(60):
                if (base/"access/verify.sock").exists():
                    break
                time.sleep(.1)
            else:
                raise AssertionError("verifier socket unavailable")
            for action in ("read","forged","cross","cancel"):
                assert execute(phi,"/fixture/access",action) == "verified"
                evidence[action] = True
            (base/"control/wrong-workspace").touch()
            for action in ("wrong_workspace_read", "wrong_workspace_authorize"):
                assert execute(phi,"/fixture/access",action) == "verified"
                evidence[action] = True
            (base/"control/wrong-workspace").unlink()
            (base/"control/revoked").touch()
            assert execute(phi,"/fixture/access","revoked") == "verified"
            evidence["revoked"] = True
            (base/"control/revoked").unlink()
            (base/"access/verify.sock").rename(base/"access/offline.sock")
            assert execute(phi,"/fixture/access","missing") == "verified"
            evidence['missing_socket_denied'] = True
            (base/"access/offline.sock").rename(base/"access/verify.sock")
            def job(action):
                for stale in (base/"phi/started", base/"phi/admission.sock", base/"source/output.txt"):
                    stale.unlink(missing_ok=True)
                if action != "success": (base/"phi/slow").touch()
                process = subprocess.Popen(["docker","exec",phi,"/fixture/access","job"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
                clientscript = "import socket,time;from pathlib import Path;\nwhile not Path('/state/admission.sock').exists(): time.sleep(.01)\ns=socket.socket(socket.AF_UNIX);s.connect('/state/admission.sock');\nwhile not Path('/state/started').exists(): time.sleep(.01)\n"
                if action == "cancel": clientscript += "s.close();print('cancelled')"
                else: clientscript += "print(s.recv(128).decode().strip());s.close()"
                client = subprocess.Popen(["docker","exec",phi,"python","-c",clientscript],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
                try:
                    if action == "revoke":
                        deadline = time.monotonic()+3
                        while not (base/"phi/started").exists():
                            assert time.monotonic()<deadline, "worker did not start"
                            time.sleep(.01)
                        (base/"control/revoked").touch()
                    stdout, stderr = client.communicate(timeout=5)
                    assert client.returncode == 0, stderr
                    process.communicate(timeout=5)
                    assert process.returncode == 0
                    if action == "success":
                        assert stdout.strip() == "complete"
                        assert (base/"source/output.txt").read_text() == "SYNTHETIC_SENSITIVE_RESULT"
                    else:
                        assert stdout.strip() == ("cancelled" if action == "cancel" else "unavailable")
                        assert not (base/"source/output.txt").exists()
                    assert not list((base/"phi").glob("private-job-*"))
                    evidence['active_' + action] = True
                finally:
                    for child in (client,process):
                        if child.poll() is None: child.kill();child.communicate()
                    (base/"control/revoked").unlink(missing_ok=True)
                    (base/"phi/slow").unlink(missing_ok=True)
            for action in ("success","cancel","revoke"): job(action)
            controlprobe = "import socket; connections=[socket.create_connection(('"+otherip+"',port),timeout=2) for port in (8000,8443,8053,3128)]; assert all(connection.recv(64)==b'SYNTHETIC_LISTENER' for connection in connections)"
            udpprobe = "import socket;s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.settimeout(.5);s.sendto(b'fixture',('"+otherip+"',8053));assert s.recv(64)==b'SYNTHETIC_UDP'"
            execute(unrelated,"python","-c",controlprobe)
            execute(unrelated,"python","-c",udpprobe)
            evidence['positive_listener_control'] = True
            command("docker","network","connect",othernet,phi)
            try:
                execute(phi,"python","-c",controlprobe)
                execute(phi,"python","-c",udpprobe)
                evidence['relaxed_network_control'] = True
            finally:
                command("docker","network","disconnect",othernet,phi)
            negative_udp = subprocess.run(["docker","exec",phi,"python","-c",udpprobe],capture_output=True,timeout=3)
            assert negative_udp.returncode != 0 and (b"TimeoutError" in negative_udp.stderr or b"OSError" in negative_udp.stderr)
            evidence['controlled_udp_denied'] = True
            # All probes execute inside the real processor network namespace.
            probe = r'''import json,os,socket,subprocess,urllib.request
from pathlib import Path
result={}
def denied(host,port):
 try:
  connection=socket.create_connection((host,port),timeout=.4);connection.close();return False
 except OSError:return True
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
result['local_model']=opener.open('http://__MODEL_IP__:8000/infer',timeout=2).read()==b'SYNTHETIC_MODEL_TEXT'
result['source']=opener.open('http://__SOURCE_IP__:8000/dataset',timeout=2).read()==b'SYNTHETIC_DATASET'
result['unrelated_peer_denied']=denied('__OTHER_IP__',8000)
result['controlled_ip_denied']=denied('__OTHER_IP__',8443)
result['controlled_tcp_listener_denied']=denied('__OTHER_IP__',8053)
result['proxy_denied']=denied('__OTHER_IP__',3128)
try:
 opener.open('http://__SOURCE_IP__:8000/arbitrary?url=http://192.0.2.1',timeout=2)
 result['source_proxy_denied']=False
except urllib.error.HTTPError as error:
 result['source_proxy_denied']=error.code==403
result['subprocess_denied']=subprocess.run(['python','-c',"import socket;socket.create_connection(('__OTHER_IP__',8443),timeout=.4)"],capture_output=True).returncode!=0
result['public_state_denied']=not Path('/state/public-only').exists() and not Path('/public').exists()
result['no_credentials']=not any(any(part in key.upper() for part in ('TOKEN','SECRET','API_KEY','PROXY')) for key in os.environ)
print(json.dumps(result))
'''.replace('__MODEL_IP__',modelip).replace('__SOURCE_IP__',sourceip).replace('__OTHER_IP__',otherip)
            evidence.update(json.loads(execute(phi,"python","-c",probe)))
            publicprobe = "import json,urllib.request;from pathlib import Path;print(json.dumps({'phi_state_denied':not Path('/state/phi-only').exists() and not Path('/phi').exists(),'status_only':urllib.request.urlopen('http://"+statusip+":8000/status').read()==b'{\"status\":\"complete\"}'}))"
            evidence.update(json.loads(execute(public,"python","-c",publicprobe)))

            configurations = [json.loads(command("docker","inspect",name))[0] for name in containers]
            for container in configurations:
                assert container['HostConfig']['ReadonlyRootfs']
                assert container['HostConfig']['CapDrop'] == ['ALL']
                assert not container['HostConfig']['Privileged']
                assert not container['HostConfig']['PortBindings']
                assert all(mount['Destination'] != '/var/run/docker.sock' for mount in container['Mounts'])
            evidence['config_sha256'] = hashlib.sha256(json.dumps(configurations,sort_keys=True).encode()).hexdigest()
            assert all(value is True for key,value in evidence.items() if key not in ('status','image','config_sha256')), evidence
            print(json.dumps(evidence,sort_keys=True))
            return evidence
        finally:
            cleanup(containers, networks)

if __name__ == "__main__":
    run()
