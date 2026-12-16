"""Check the rendered Kubernetes API objects against compose, including disabled profiles."""
import subprocess
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parent

def render(*args):
    return list(yaml.safe_load_all(subprocess.check_output(
        ['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *args], text=True)))

def test():
    docs = render('--set', 'stub.enabled=true,stub.git.enabled=true,sessionhost.enabled=true')
    workloads = {d['metadata']['name']: d for d in docs if d and d['kind'] in ('StatefulSet', 'Deployment')}
    compose = yaml.safe_load((ROOT.parent / 'compose.yaml').read_text())['services']
    for key in ('CODEAF_GITHUB_CLIENT_ID', 'CODEAF_GITHUB_APP_SLUG', 'CODEAF_GITHUB_APP_NAME'):
        assert key in compose['codeaf']['environment']
        assert key + '=' in (ROOT.parent / '.env.example').read_text()
    for name, service in compose.items():
        pod = workloads[name]['spec']['template']['spec']
        env = {e['name']: e for e in pod['containers'][0]['env']}
        assert not set(service.get('environment', {})) - env.keys(), (name, 'missing compose env')
        for key in ('CODEAF_SERVER_KEY', 'CODEAF_FACTORY_TOKEN', 'AGENTFIELD_API_KEY', 'GH_TOKEN', 'OPENROUTER_API_KEY'):
            if key in env:
                assert 'secretKeyRef' in env[key].get('valueFrom', {}), (name, key)
        assert pod['automountServiceAccountToken'] is False
        assert pod['containers'][0]['securityContext']['seccompProfile']['type'] == 'RuntimeDefault'
        assert workloads[name]['kind'] == ('Deployment' if name in ('modelstub', 'gitstub') else 'StatefulSet')
    for name in ('agentfield', 'codeaf', 'relay', 'sessionhost', 'pr-af'):
        assert len(workloads[name]['spec']['volumeClaimTemplates']) == 1
        refused('--set', name.replace('pr-af', 'prAf') + '.replicas=2')
    refused('--set', 'sweAf.replicas=2')
    render('--set', 'sweAf.replicas=2,sweAf.multiInstance=true,runner.replicas=2')
    runner_service = next(d for d in docs if d and d['kind'] == 'Service' and d['metadata']['name'] == 'runner')
    assert runner_service['spec']['clusterIP'] == 'None' and not runner_service['spec'].get('ports')
    for name in ('runner', 'swe-af'):
        assert len(workloads[name]['spec']['volumeClaimTemplates']) == 1
    runner_env = workloads['runner']['spec']['template']['spec']['containers'][0]['env']
    assert next(e for e in runner_env if e['name'] == 'CODEAF_FACTORY_NODE_ID')['valueFrom']['fieldRef']['fieldPath'] == 'metadata.name'
    cap = workloads['sessionhost']['spec']['template']['spec']['containers'][0]['securityContext']['capabilities']
    assert cap == {'drop': ['ALL'], 'add': ['SETUID', 'SETGID', 'CHOWN', 'KILL', 'SETPCAP']}
    assert 'sessionhost' not in {d['metadata']['name'] for d in render() if d and d['kind'] == 'StatefulSet'}
    policies = {d['metadata']['name']: d['spec'] for d in docs if d and d['kind'] == 'NetworkPolicy'}
    session = policies['sessionhost']
    peers = [p.get('podSelector', {}).get('matchLabels', {}).get('app.kubernetes.io/component')
             for e in session['egress'] for p in e.get('to', []) if 'podSelector' in p and 'namespaceSelector' not in p]
    assert peers == ['codeaf'], peers
    # Runners reach the public internet on 443/80 only, never private ranges, unless the switch seals them.
    def internet(spec):
        return [e for e in spec.get('egress', []) if any('ipBlock' in p for p in e.get('to', []))]
    runner_internet = internet(policies['runner'])
    assert len(runner_internet) == 1, runner_internet
    assert runner_internet[0]['ports'] == [{'protocol': 'TCP', 'port': 443}, {'protocol': 'TCP', 'port': 80}], runner_internet
    block = runner_internet[0]['to'][0]['ipBlock']
    assert block['cidr'] == '0.0.0.0/0' and {'10.0.0.0/8', '169.254.0.0/16'} <= set(block['except']), block
    sealed = {d['metadata']['name']: d['spec'] for d in render('--set', 'networkPolicy.runnerInternet=false')
              if d and d['kind'] == 'NetworkPolicy'}
    assert internet(sealed['runner']) == [], sealed['runner']
    assert internet(sealed['swe-af']) == internet(policies['swe-af'])
    # The only destination-free egress is DNS: any resolver (kube-dns, a node-local cache, a cloud resolver), port 53 only.
    dns = [{'protocol': 'UDP', 'port': 53}, {'protocol': 'TCP', 'port': 53}]
    for name, spec in policies.items():
        open_rules = [e for e in spec.get('egress', []) if 'to' not in e]
        assert open_rules == [{'ports': dns}], (name, open_rules)
    for values in (
        ROOT / 'chart/values.yaml',
        ROOT / 'chart/values-local.yaml',
        ROOT / 'chart/values-gke.yaml',
        *sorted((ROOT / 'examples').glob('*/values.yaml')),
    ):
        subprocess.run(['helm', 'lint', str(ROOT / 'chart'), '-f', str(values)], check=True)
        render('-f', str(values))
    secret = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), '--set',
                             'runner.env.OPENROUTER_API_KEY=unsafe'], capture_output=True, text=True)
    assert secret.returncode and 'existingSecret' in secret.stderr
    gke = render('-f', str(ROOT / 'chart/values-gke.yaml'))
    health = {d['metadata']['name']: d['spec']['healthCheck']['requestPath'] for d in gke if d and d['kind'] == 'BackendConfig'}
    assert health == {'codeaf': '/v1/about', 'relay': '/p/health'}
    # Runners: a factory step needs user namespaces, so only the runner's seccomp profile may change, and
    # any service may be placed on a pool (a runner on nodes whose kernel has Landlock).
    def pods(*args):
        return {d['metadata']['name']: d['spec']['template']['spec'] for d in render(*args)
                if d and d['kind'] in ('StatefulSet', 'Deployment')}
    placed = pods('--set', 'runner.seccompProfile.type=Unconfined,runner.appArmorProfile.type=Unconfined,runner.nodeSelector.pool=runner',
                  '--set-json', 'runner.tolerations=[{"key":"pool","operator":"Equal","value":"runner","effect":"NoSchedule"}]')
    assert placed['runner']['containers'][0]['securityContext']['seccompProfile'] == {'type': 'Unconfined'}
    assert placed['runner']['containers'][0]['securityContext']['appArmorProfile'] == {'type': 'Unconfined'}
    assert 'appArmorProfile' not in workloads['runner']['spec']['template']['spec']['containers'][0]['securityContext']
    assert placed['runner']['nodeSelector'] == {'pool': 'runner'}
    assert placed['runner']['tolerations'][0]['key'] == 'pool'
    for name, pod in placed.items():
        if name != 'runner':
            assert pod['containers'][0]['securityContext']['seccompProfile'] == {'type': 'RuntimeDefault'}, name
            assert 'nodeSelector' not in pod and 'tolerations' not in pod, name
            assert 'appArmorProfile' not in pod['containers'][0]['securityContext'], name
    local = pods('--set', 'runner.seccompProfile.type=Localhost,runner.seccompProfile.localhostProfile=profiles/runner.json')
    assert local['runner']['containers'][0]['securityContext']['seccompProfile'] == {
        'type': 'Localhost', 'localhostProfile': 'profiles/runner.json'}
    for bad in (('--set', 'runner.seccompProfile.type=Localhost'),
                ('--set', 'runner.seccompProfile.type=Privileged'),
                ('--set', 'runner.seccompProfile.type=Unconfined,runner.seccompProfile.localhostProfile=x.json')):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *bad], capture_output=True, text=True)
        assert out.returncode and 'seccompProfile' in out.stderr, (bad, out.stderr)
    for bad in (('--set', 'runner.appArmorProfile.type=Localhost'), ('--set', 'runner.appArmorProfile.type=Privileged')):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *bad], capture_output=True, text=True)
        assert out.returncode and 'appArmorProfile' in out.stderr, (bad, out.stderr)
    for key in ('codeaf', 'sessionhost', 'sweAf', 'prAf', 'relay', 'agentfield', 'stub'):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), '--set',
                              f'{key}.seccompProfile.type=Unconfined'], capture_output=True, text=True)
        assert out.returncode and 'only the runner' in out.stderr, (key, out.stderr)
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), '--set',
                              f'{key}.appArmorProfile.type=Unconfined'], capture_output=True, text=True)
        assert out.returncode and 'only the runner' in out.stderr, (key, out.stderr)
    for mode in ('none', 'nodePort', 'loadBalancer', 'ingress'):
        render('--set', f'expose.type={mode}')
    # Per-service tlsSecret overrides expose.ingress.tlsSecret; shared tlsSecret still works alone.
    shared_tls = {d['metadata']['name']: d['spec']['tls'] for d in render(
        '--set', 'expose.type=ingress,expose.ingress.tlsSecret=shared-tls')
        if d and d['kind'] == 'Ingress'}
    assert shared_tls['codeaf'][0]['secretName'] == 'shared-tls', shared_tls
    assert shared_tls['relay'][0]['secretName'] == 'shared-tls', shared_tls
    per_svc_tls = {d['metadata']['name']: d['spec']['tls'] for d in render(
        '--set', 'expose.type=ingress,expose.ingress.tlsSecret=shared-tls,expose.codeaf.tlsSecret=codeaf-tls,expose.relay.tlsSecret=relay-tls')
        if d and d['kind'] == 'Ingress'}
    assert per_svc_tls['codeaf'][0]['secretName'] == 'codeaf-tls', per_svc_tls
    assert per_svc_tls['relay'][0]['secretName'] == 'relay-tls', per_svc_tls
    assert per_svc_tls['codeaf'][0]['secretName'] != per_svc_tls['relay'][0]['secretName']
    # Per-service resources and storageSize validate against values.schema.json and render.
    sized = {d['metadata']['name']: d for d in render(
        '--set', 'codeaf.storageSize=20Gi,codeaf.resources.requests.memory=256Mi')
        if d and d['kind'] == 'StatefulSet'}
    assert sized['codeaf']['spec']['volumeClaimTemplates'][0]['spec']['resources']['requests']['storage'] == '20Gi'
    assert sized['codeaf']['spec']['template']['spec']['containers'][0]['resources']['requests']['memory'] == '256Mi'
    # codeaf.publicUrl must be https://<host> with no port and no path (served on 443).
    for bad_url in ('https://org.example.com:8443', 'https://org.example.com/path', 'http://org.example.com'):
        refused('--set', f'codeaf.publicUrl={bad_url}', expect=('publicurl',))
    print('PASS chart: compose environment parity, secrets, storage, identities, fencing, runner placement, policies, refusals and all values')

def refused(*args, expect=('singleton', 'multiinstance')):
    out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *args], capture_output=True, text=True)
    assert out.returncode and any(word in out.stderr.lower() for word in expect), out.stderr

if __name__ == '__main__':
    test()
