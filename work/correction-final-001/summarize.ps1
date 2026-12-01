$ErrorActionPreference='Stop'
$root=(Get-Location).Path
$cases=@(
 @('A-main-only-correction-final02','finished',4,1,'accepted'),
 @('B-worker-correction-final02','finished',7,2,'accepted'),
 @('C-main-then-worker-final02','finished',7,2,'accepted'),
 @('negative-worker-execution-budget-final01','finished',7,2,'rejected'),
 @('negative-budget-final01','blocked',2,1,''),
 @('negative-opt-out','blocked',2,1,''),
 @('negative-repeat-failure','blocked',3,1,'rejected'),
 @('provider-refused','blocked',2,1,''),
 @('provider-unknown','unknown',2,1,''),
 @('provider-length','blocked',2,1,''),
 @('provider-tool-calls','blocked',2,1,''),
 @('provider-mixed','blocked',2,1,''),
 @('mixed-source','blocked',2,1,'')
)
$results=@()
foreach($case in $cases) {
 $path='work/correction-acceptance-001/'+$case[0]
 $run=Get-Content -Raw -LiteralPath ($path+'/run.json')|ConvertFrom-Json
 $checkpoint=Get-Content -Raw -LiteralPath ($path+'/checkpoint.json')|ConvertFrom-Json
 $frames=Get-Content -Raw -LiteralPath ($path+'/provider-frames.json')|ConvertFrom-Json
 $correction=$checkpoint.correction
 if($run.state -ne $case[1] -or @($frames).Count -ne $case[2] -or @($run.actions).Count -ne $case[3] -or
    [string]$correction.outcome -ne $case[4]) {throw "Case summary differs: $($case[0])"}
 foreach($action in $run.actions) {
  if($action.state -ne 'observed' -or $action.execution_id -le 0){throw "Execution not observed: $($case[0])"}
 }
 if($null -ne $correction) {
  $original=@($run.invocations|Where-Object id -eq $correction.source_invocation)
  if($original.Count -ne 1 -or $original[0].state -ne 'invalid_output' -or $correction.source_invocation -eq $correction.new_invocation){
   throw "Original failure lost: $($case[0])"
  }
 }
 $results+= [ordered]@{case=$case[0];state=$run.state;provider_requests=@($frames).Count;executions=@($run.actions).Count;
  correction_outcome=$correction.outcome;evidence=$path;verified=$true}
}
$recovery=@(
 @('002','reserved-restart','finished',2,'accepted'),
 @('002','append-restart','finished',2,'accepted'),
 @('002','reservation-rollback','finished',2,'accepted'),
 @('002','concurrent','finished',2,'accepted'),
 @('002','revoke-before-send','blocked',1,'not_sent'),
 @('003','cancel-orphan','cancelled',2,'cancelled'),
 @('003','application-reject','blocked',2,'rejected'),
 @('003','unknown-correction','unknown',2,'unknown'),
 @('003','corrupt-receipt','blocked',1,'')
)
foreach($case in $recovery) {
 $path='work/correction-recovery-'+$case[0]+'/'+$case[1]
 $run=Get-Content -Raw -LiteralPath ($path+'/run.json')|ConvertFrom-Json
 $saved=Get-Content -Raw -LiteralPath ($path+'/checkpoint.json')|ConvertFrom-Json
 $frames=Get-Content -Raw -LiteralPath ($path+'/provider-frames.json')|ConvertFrom-Json
 $correction=$saved.checkpoint.correction
 if($run.state -ne $case[2] -or @($frames).Count -ne $case[3] -or [string]$correction.outcome -ne $case[4] -or @($run.actions).Count -ne 0){
  throw "Recovery summary differs: $($case[1])"
 }
 $results+=[ordered]@{case=$case[1];state=$run.state;provider_requests=@($frames).Count;executions=0;
  correction_outcome=$correction.outcome;evidence=$path;verified=$true}
}
$legacy=Get-Content -Raw -LiteralPath work/correction-final-001/legacy-resumed.log
$legacyPass=$legacy.Contains('PASS all 16 remaining legacy suites')
$report=[ordered]@{
 baseline='a02b44b6a2fa82afb11274010775ce833cb0727a'
 source_manifest='docs/verification/correction-contract-001/source-manifest.json'
 working_tree='uncommitted'
 real_model_calls=0
 research_target_requests=0
 deterministic_cases=$results
 checks=@(
  [ordered]@{command='go vet ./...';exit_code=0;log='work/correction-final-001/vet.log'},
  [ordered]@{command='go test -race -count=1 ./...';exit_code=0;tested_packages=19;log='work/correction-final-001/race.log'},
  [ordered]@{command='go vet ./internal/exportcheck';exit_code=0;log='work/correction-final-001/final-exportcheck-vet.log'},
  [ordered]@{command='sh integration/verify_v041.sh';exit_code=1;reason='Stopped at Go build VCS stamping hang; Go prerequisites passed';log='work/correction-final-001/legacy.log'},
  [ordered]@{command='sh work/correction-final-001/legacy-remaining.sh';exit_code=$(if($legacyPass){0}else{$null});passed=$legacyPass;log='work/correction-final-001/legacy-resumed.log'}
 )
 scope_limits=@('Missing-citation correction remains disabled','Complete inline chat receipts only',
  'Unbound legacy reservations stop explicitly','No real-model success-rate or research-quality claim')
}
$report|ConvertTo-Json -Depth 10|Set-Content -Encoding utf8 -LiteralPath docs/verification/correction-contract-001/test-results.json
Write-Output ("Verified {0} deterministic cases; remaining legacy suites passed: {1}" -f $results.Count,$legacyPass)
