# Exercise reporting decisions without a GitHub token, network calls or real issues.
require_relative 'compat-report'

def changes(result, check, issues = [], target = 'rclone')
  job = {'result' => result, 'outputs' => {'check' => check, 'version' => 'v1.23.4 `@user`'}}
  calls = []
  Compatibility.update(target, job, issues, 'https://example.invalid/run') do |method, suffix, fields|
    calls << [method, suffix, fields]
  end
  calls
end

create = changes('failure', 'failure')
abort 'expected a new report' unless create.size == 1 && create.first[0, 2] == ['POST', '']
body = create.first.last.fetch(:body)
abort 'unsafe version' if body.include?('@')
issue = {'number' => 13, 'user' => {'login' => 'github-actions[bot]'}, 'body' => body, 'state' => 'open'}
update = changes('failure', 'failure', [issue])
abort 'duplicate report' unless update.size == 1 && update.first[0, 2] == ['PATCH', '/13']
abort 'cross-target match' unless changes('failure', 'failure', [issue], 'arch').first[1].empty?
[issue.merge('user' => {'login' => 'someone'}), issue.merge('pull_request' => {})].each do |other|
  abort 'modified an unrelated issue' unless changes('failure', 'failure', [other]) == create
end
[['failure', 'skipped'], ['failure', nil], ['cancelled', 'failure'], ['failure', 'success']].each do |result, check|
  abort 'reported inconclusive result' unless changes(result, check, [issue]).empty?
end
abort 'unexpected passing report' unless changes('success', 'success').empty?
recovery = changes('success', 'success', [issue])
abort 'missing recovery comment' unless recovery.first[0, 2] == ['POST', '/13/comments']
abort 'not closed' unless recovery.last == ['PATCH', '/13', {state: 'closed', state_reason: 'completed'}]
closed = issue.merge('state' => 'closed', 'state_reason' => 'completed')
abort 'duplicate recovery' unless changes('success', 'success', [closed]).empty?
abort 'did not reuse prior report' unless changes('failure', 'failure', [closed]) == update
abort 'ignored maintainer decision' unless changes('failure', 'failure', [closed.merge('state_reason' => 'not_planned')]).empty?
puts 'Compatibility issue creation, deduplication, recovery and suppression passed.'
