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
        assert pod['enableServiceLinks'] is False, name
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
    smtp_egress()
    afi_secret_refs()
    secret_env_render()
    secret_env_refusals()
    secret_env_no_plaintext()
    print('PASS chart: compose environment parity, secrets, storage, identities, fencing, runner placement, policies, mail egress, refusals, secretEnv and all values')

def smtp_egress():
    # Only the codeaf policy reaches the internet on networkPolicy.smtpPorts (invitation mail), with the private
    # ranges excepted; no other policy gains those ports, and an empty list removes the rule.
    docs = render('--set', 'stub.enabled=true,stub.git.enabled=true,sessionhost.enabled=true')
    policies = {d['metadata']['name']: d['spec'] for d in docs if d and d['kind'] == 'NetworkPolicy'}
    mail = [e for e in policies['codeaf']['egress'] if {'protocol': 'TCP', 'port': 587} in e.get('ports', [])]
    assert len(mail) == 1, mail
    assert mail[0]['ports'] == [{'protocol': 'TCP', 'port': 587}, {'protocol': 'TCP', 'port': 465}], mail[0]
    block = mail[0]['to'][0]['ipBlock']
    assert block['cidr'] == '0.0.0.0/0', block
    assert {'10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', '169.254.0.0/16', '100.64.0.0/10'} <= set(block['except']), block
    for name, spec in policies.items():
        if name != 'codeaf':
            assert not [e for e in spec.get('egress', []) if {'protocol': 'TCP', 'port': 587} in e.get('ports', [])], (name, 'mail port leaked')
    for args in (('--set-json', 'networkPolicy.smtpPorts=[]'), ('--set', 'networkPolicy.smtpPorts=null')):
        sealed = {d['metadata']['name']: d['spec'] for d in render(*args) if d and d['kind'] == 'NetworkPolicy'}
        for name, spec in sealed.items():
            assert not [e for e in spec.get('egress', []) if {'protocol': 'TCP', 'port': 587} in e.get('ports', [])], (name, args)
    wider = render('--set', 'networkPolicy.extraPrivateCidrs[0]=10.8.0.0/16,networkPolicy.smtpPorts[0]=2525')
    codeaf = next(d for d in wider if d and d['kind'] == 'NetworkPolicy' and d['metadata']['name'] == 'codeaf')['spec']
    rule = next(e for e in codeaf['egress'] if {'protocol': 'TCP', 'port': 2525} in e.get('ports', []))
    assert '10.8.0.0/16' in rule['to'][0]['ipBlock']['except'], rule
    for bad in (('--set', 'networkPolicy.smtpPorts[0]=70000'), ('--set', 'networkPolicy.smtpPorts=587')):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *bad], capture_output=True, text=True)
        assert out.returncode and 'smtpPorts' in out.stderr, (bad, out.stderr)


def afi_secret_refs():
    # Afi's Gmail, Calendar and Slack sources: the three secrets render as optional refs to the release's Secret,
    # and the three plain values render as empty env entries, never as secrets.
    codeaf = next(d for d in render() if d and d['kind'] == 'StatefulSet' and d['metadata']['name'] == 'codeaf')
    env = {e['name']: e for e in codeaf['spec']['template']['spec']['containers'][0]['env']}
    for name in ('CODEAF_AFI_SOURCE_KEY', 'CODEAF_AFI_GOOGLE_CLIENT_SECRET', 'CODEAF_AFI_SLACK_CLIENT_SECRET'):
        assert env[name]['valueFrom']['secretKeyRef'] == {'name': 'codeaf-org', 'key': name, 'optional': True}, (name, env.get(name))
    for name in ('CODEAF_AFI_REDIRECT_ORIGIN', 'CODEAF_AFI_GOOGLE_CLIENT_ID', 'CODEAF_AFI_SLACK_CLIENT_ID'):
        assert env[name] == {'name': name, 'value': ''}, (name, env.get(name))
    for name in ('swe-af', 'pr-af', 'relay', 'runner', 'agentfield'):
        pod = next(d for d in render() if d and d['kind'] in ('StatefulSet', 'Deployment') and d['metadata']['name'] == name)
        assert not [e for e in pod['spec']['template']['spec']['containers'][0]['env'] if e['name'].startswith('CODEAF_AFI_')], name

# Operators wire extra secret env vars from their own Secrets through <service>.secretEnv; the chart's own wiring wins.
SECRET_ENV = ('--set-json', 'agentfield.secretEnv={"SOME_WEBHOOK_SECRET":{"name":"hooks","key":"webhook-secret"},'
              '"OTHER_TOKEN":{"name":"hooks","key":"other-token","optional":true}},'
              'codeaf.secretEnv={"ADDON_TOKEN":{"name":"addons","key":"shared-token"}}')


def secret_env_render():
    pods = {d['metadata']['name']: d['spec']['template']['spec']['containers'][0]['env']
            for d in render(*SECRET_ENV) if d and d['kind'] in ('StatefulSet', 'Deployment')}
    for name, expected in (('agentfield', {'SOME_WEBHOOK_SECRET': ('hooks', 'webhook-secret', False),
                                           'OTHER_TOKEN': ('hooks', 'other-token', True)}),
                           ('codeaf', {'ADDON_TOKEN': ('addons', 'shared-token', False)})):
        refs = {e['name']: e['valueFrom']['secretKeyRef'] for e in pods[name]
                if 'valueFrom' in e and 'secretKeyRef' in e['valueFrom']}
        for var, (secret, key, optional) in expected.items():
            assert refs[var] == {'name': secret, 'key': key, 'optional': optional}, (name, var, refs.get(var))
        # Entries render after the chart's own env and secrets, in sorted key order, and nowhere else.
        names = [e['name'] for e in pods[name]]
        ours = [n for n in names if refs.get(n, {}).get('name') in ('hooks', 'addons')]
        assert ours == sorted(expected), (name, ours)
        built_in_secrets = yaml.safe_load((ROOT / 'chart/files/workloads.yaml').read_text())[name]['secrets']
        assert names.index(ours[0]) > max(names.index(k) for k in built_in_secrets), (name, names)
    for name, env in pods.items():
        if name not in ('agentfield', 'codeaf'):
            assert not [e for e in env if e.get('valueFrom', {}).get('secretKeyRef', {}).get('name') in ('hooks', 'addons')], name
    # An entry with only name and key renders optional: false; the schema refuses anything else.
    plain = render('--set-json', 'relay.secretEnv={"RELAY_TOKEN":{"name":"relay","key":"token"}}')
    relay = next(d for d in plain if d and d['kind'] == 'StatefulSet' and d['metadata']['name'] == 'relay')['spec']['template']['spec']['containers'][0]['env']
    assert next(e for e in relay if e['name'] == 'RELAY_TOKEN')['valueFrom']['secretKeyRef'] == {
        'name': 'relay', 'key': 'token', 'optional': False}
    for bad in ('{"X":{"name":"s","key":"k","extra":1}}', '{"X":{"name":"s"}}', '{"X":"s-k"}', '{"X":{"name":1,"key":"k"}}'):
        out = subprocess.run(['helm', 'lint', str(ROOT / 'chart'), '--set-json', 'relay.secretEnv=' + bad],
                             capture_output=True, text=True)
        assert out.returncode and 'secretEnv' in out.stdout + out.stderr, (bad, out.stdout + out.stderr)


def secret_env_refusals():
    # A bad env var name, a missing key, and a collision with a built-in secret or plain env var each fail
    # with a message naming the service and key.
    # Each refusal is the template's own message, with or without the values schema in front of it.
    for service, value, word in (
        ('agentfield', '{"lower-case":{"name":"s","key":"k"}}', 'lower-case'),
        ('agentfield', '{"1BAD":{"name":"s","key":"k"}}', '1BAD'),
        ('codeaf', '{"GOOD_NAME":{"name":"s","key":""}}', 'GOOD_NAME'),
        ('codeaf', '{"GOOD_NAME":{"name":"","key":"k"}}', 'GOOD_NAME'),
        ('agentfield', '{"AGENTFIELD_API_KEY":{"name":"s","key":"k"}}', 'AGENTFIELD_API_KEY'),
        ('codeaf', '{"OPENROUTER_API_KEY":{"name":"s","key":"k"}}', 'OPENROUTER_API_KEY'),
        ('codeaf', '{"CODEAF_ORG_NAME":{"name":"s","key":"k"}}', 'CODEAF_ORG_NAME'),
        ('relay', '{"CODEAF_RELAY_STATUS":{"name":"s","key":"k"}}', 'CODEAF_RELAY_STATUS'),
    ):
        for extra in ((), ('--skip-schema-validation',)):
            out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *extra, '--set-json', service + '.secretEnv=' + value],
                                 capture_output=True, text=True)
            assert out.returncode and service + '.secretEnv.' + word in out.stderr, (service, value, extra, out.stderr)
    # A non-object entry is a shape error: the schema names it, and the template names it when the schema is skipped.
    for extra, expected in (((), 'relay/secretEnv/X'), (('--skip-schema-validation',), 'relay.secretEnv.X')):
        out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *extra, '--set-json', 'relay.secretEnv={"X":"s-k"}'],
                             capture_output=True, text=True)
        assert out.returncode and expected in out.stderr, (extra, out.stderr)


def secret_env_no_plaintext():
    # Every secret env var is a reference; no manifest carries a secret value, whichever keys are wired.
    # The chart's own contract names which env vars are secrets; the operator's secretEnv entries join them.
    built_in = {key for service in yaml.safe_load((ROOT / 'chart/files/workloads.yaml').read_text()).values()
                for key in service.get('secrets', {})}
    for args in (SECRET_ENV, ('--set', 'stub.enabled=true,stub.git.enabled=true,sessionhost.enabled=true')):
        docs = render(*args)
        for d in docs:
            if not d or d['kind'] not in ('StatefulSet', 'Deployment'):
                continue
            for e in d['spec']['template']['spec']['containers'][0]['env']:
                if e['name'] in built_in or e.get('valueFrom', {}).get('secretKeyRef', {}).get('name') in ('hooks', 'addons'):
                    assert 'value' not in e and e['valueFrom']['secretKeyRef']['key'], (d['metadata']['name'], e)
                    assert set(e['valueFrom']['secretKeyRef']) <= {'name', 'key', 'optional'}, e
    # Rendered as text, the manifests name secret keys but never carry their values.
    text = subprocess.check_output(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *SECRET_ENV], text=True)
    assert 'webhook-secret' in text and 'shared-token' in text
    for plaintext in ('value: ' + 'cfs_', 'value: ' + 'sk-or-', 'BEGIN ' + 'PRIVATE KEY'):
        assert plaintext not in text, plaintext


def refused(*args, expect=('singleton', 'multiinstance')):
    out = subprocess.run(['helm', 'template', 'codeaf-org', str(ROOT / 'chart'), *args], capture_output=True, text=True)
    assert out.returncode and any(word in out.stderr.lower() for word in expect), out.stderr

if __name__ == '__main__':
    test()
