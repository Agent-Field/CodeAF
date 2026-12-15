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
    for values in ('values.yaml', 'values-local.yaml', 'values-gke.yaml'):
        subprocess.run(['helm', 'lint', str(ROOT / 'chart'), '-f', str(ROOT / 'chart' / values)], check=True)
        render('-f', str(ROOT / 'chart' / values))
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
    test_image_pull_secrets()
    test_agentfield_only()
    test_secret_env()
    print('PASS chart: compose environment parity, secrets, storage, identities, fencing, runner placement, policies, refusals, pull secrets, agentfield-only, secretEnv and all values')

def test_image_pull_secrets():
    # imagePullSecrets appears on every pod spec when set, and nowhere when empty.
    default_pods = [d['spec']['template']['spec'] for d in render() if d and d['kind'] in ('StatefulSet', 'Deployment')]
    assert default_pods and all('imagePullSecrets' not in pod for pod in default_pods)

    for pull_arg in ('imagePullSecrets[0].name=registry-pull', 'imagePullSecrets[0]=registry-pull'):
        docs = render('--set', f'{pull_arg},stub.enabled=true,stub.git.enabled=true,sessionhost.enabled=true')
        workloads = {d['metadata']['name']: d['spec']['template']['spec'] for d in docs if d and d['kind'] in ('StatefulSet', 'Deployment')}
        assert {'agentfield', 'codeaf', 'relay', 'runner', 'swe-af', 'pr-af', 'sessionhost', 'modelstub', 'gitstub'} == set(workloads)
        for name, pod in workloads.items():
            assert pod.get('imagePullSecrets') == [{'name': 'registry-pull'}], (pull_arg, name, pod.get('imagePullSecrets'))

def test_agentfield_only():
    # org.enabled=false renders only agentfield (plus its networkpolicy/service/expose if enabled) and passes schema.
    subprocess.run(['helm', 'lint', str(ROOT / 'chart'), '--set', 'org.enabled=false'], check=True)
    docs = render('--set', 'org.enabled=false,stub.enabled=true,stub.git.enabled=true,sessionhost.enabled=true')
    by_kind = {}
    for d in docs:
        if d:
            by_kind.setdefault(d['kind'], set()).add(d['metadata']['name'])
    assert by_kind == {
        'StatefulSet': {'agentfield'},
        'Service': {'agentfield'},
        'NetworkPolicy': {'agentfield'},
        'ConfigMap': {'agentfield-config'},
    }, by_kind
    af_pod = next(d['spec']['template']['spec'] for d in docs if d and d['kind'] == 'StatefulSet')
    secret_keys = {e['valueFrom']['secretKeyRef']['key'] for e in af_pod['containers'][0]['env'] if 'secretKeyRef' in e.get('valueFrom', {})}
    assert secret_keys == {'AGENTFIELD_API_KEY'}, secret_keys
    af_policy = next(d['spec'] for d in docs if d and d['kind'] == 'NetworkPolicy')
    assert not af_policy.get('ingress'), af_policy
    assert af_policy['egress'] == [{'ports': [{'protocol': 'UDP', 'port': 53}, {'protocol': 'TCP', 'port': 53}]}], af_policy

    # Even with GKE values (codeaf/relay expose enabled by default), org.enabled=false emits no org Ingress/BackendConfig/ManagedCertificate.
    gke_only = render('-f', str(ROOT / 'chart/values-gke.yaml'), '--set', 'org.enabled=false,expose.agentfield.enabled=true')
    gke_kinds = {}
    for d in gke_only:
        if d:
            gke_kinds.setdefault(d['kind'], set()).add(d['metadata']['name'])
    assert gke_kinds == {
        'StatefulSet': {'agentfield'},
        'Service': {'agentfield'},
        'Ingress': {'agentfield'},
        'NetworkPolicy': {'agentfield'},
        'ConfigMap': {'agentfield-config'},
    }, gke_kinds
    af_exposed_policy = next(d['spec'] for d in gke_only if d and d['kind'] == 'NetworkPolicy')
    assert {'ports': [{'protocol': 'TCP', 'port': 8080}]} in af_exposed_policy['ingress'], af_exposed_policy

def test_secret_env():
    # Per-workload secretEnv: default existingSecret, explicit secret name, optional flag, collision and schema refusals.
    docs = render(
        '--set', 'agentfield.secretEnv.EXTRA_DEFAULT_SECRET.key=MY_KEY',
        '--set', 'agentfield.secretEnv.EXTRA_OTHER_SECRET.key=OTHER_KEY',
        '--set', 'agentfield.secretEnv.EXTRA_OTHER_SECRET.name=other-secret',
        '--set', 'agentfield.secretEnv.EXTRA_OTHER_SECRET.optional=true',
        '--set', 'codeaf.secretEnv.EXTRA_ORG_TOKEN.key=ORG_EXTRA_KEY',
        '--set', 'codeaf.secretEnv.EXTRA_ORG_TOKEN.name=extra-secret',
    )
    workloads = {d['metadata']['name']: d for d in docs if d and d['kind'] in ('StatefulSet', 'Deployment')}
    af_env = {e['name']: e for e in workloads['agentfield']['spec']['template']['spec']['containers'][0]['env']}
    assert af_env['EXTRA_DEFAULT_SECRET']['valueFrom']['secretKeyRef'] == {
        'name': 'codeaf-org', 'key': 'MY_KEY', 'optional': False
    }
    assert af_env['EXTRA_OTHER_SECRET']['valueFrom']['secretKeyRef'] == {
        'name': 'other-secret', 'key': 'OTHER_KEY', 'optional': True
    }
    codeaf_env = {e['name']: e for e in workloads['codeaf']['spec']['template']['spec']['containers'][0]['env']}
    assert codeaf_env['EXTRA_ORG_TOKEN']['valueFrom']['secretKeyRef'] == {
        'name': 'extra-secret', 'key': 'ORG_EXTRA_KEY', 'optional': False
    }

    # Collision with plain env or chart-managed secret env is refused.
    for collision in ('agentfield.secretEnv.AGENTFIELD_PORT.key=X',
                      'agentfield.secretEnv.AGENTFIELD_API_KEY.key=X',
                      'codeaf.secretEnv.CODEAF_SERVER_KEY.key=X',
                      'codeaf.secretEnv.CODEAF_ORG_NAME.key=X'):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), '--set', collision],
                             capture_output=True, text=True)
        assert out.returncode and 'collides' in out.stderr, (collision, out.stderr)

    # Bad env name or missing key is refused by values.schema.json.
    for bad in ('agentfield.secretEnv.bad-name.key=X',
                'agentfield.secretEnv.lower_name.key=X',
                'agentfield.secretEnv.1STARTS_WITH_DIGIT.key=X',
                'agentfield.secretEnv.MISSING_KEY.name=other'):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), '--set', bad],
                             capture_output=True, text=True)
        assert out.returncode, (bad, out.stderr)

def refused(*args):
    out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *args], capture_output=True, text=True)
    assert out.returncode and any(word in out.stderr.lower() for word in ('singleton', 'multiinstance')), out.stderr

if __name__ == '__main__':
    test()
