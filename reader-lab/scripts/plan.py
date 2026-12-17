#!/usr/bin/env python3
"""Enumerate the preregistered full matrix in execution order."""
import argparse,json
from pathlib import Path
def full_plan():
    plan=[]; block=0
    for rep in (1,2,3):
        for wi,workload in enumerate(('point','join','order','mixed')):
            for c in (1,8,32):
                engines=('postgres','mysql') if block%2==0 else ('mysql','postgres')
                seed=15015+rep*100000+wi*100+c
                for e in engines:
                    plan.append({'run_id':len(plan)+1,'repetition':rep,'workload':workload,
                                 'concurrency':c,'engine':e,'seed':seed})
                block+=1
    return plan
def main():
    p=argparse.ArgumentParser(); p.add_argument('--check-manifest',action='store_true')
    p.add_argument('--check-results',action='store_true'); a=p.parse_args()
    plan=full_plan()
    if a.check_manifest:
        m=json.loads(Path('run-manifest.json').read_text())
        if not (m.get('matrix_frozen') and m.get('smoke_gate')=='passed' and
                m['matrix'].get('cells')==72 and m['matrix']['full'].get('plan')==plan):
            raise SystemExit('frozen full matrix does not match executable plan')
        print('Frozen plan matches 72 executable cells.')
    elif a.check_results:
        seen={}
        for f in Path('results/full/raw').glob('*_summary.json'):
            s=json.loads(f.read_text()); seen[s['run_id']]={k:s[k] for k in plan[0]}
        if seen!={r['run_id']:r for r in plan}: raise SystemExit('observed runs differ from registered plan')
        print('All 72 run IDs and inputs match the frozen plan.')
    else: print(json.dumps(plan,indent=2))
if __name__=='__main__': main()
