#!/usr/bin/env ruby
# Validate Prometheus rules and Grafana provisioning in disposable containers.
require 'base64'
require 'json'
require 'net/http'
require 'open3'
require 'securerandom'

root = File.expand_path('../deploy/monitoring', __dir__)
docker = lambda do |*args, input: ''|
  output, status = Open3.capture2('docker', *args, stdin_data: input)
  raise "docker #{args.first} failed" unless status.success?
  output.strip
end
rules = ['-v', "#{root}/prometheus:/etc/prometheus:ro"]
puts docker.call('run', '--rm', *rules, '--entrypoint', '/bin/promtool', 'prom/prometheus:v3.5.0',
                 'check', 'config', '/etc/prometheus/prometheus.example.yml')
puts docker.call('run', '--rm', *rules, '-w', '/etc/prometheus', '--entrypoint', '/bin/promtool',
                 'prom/prometheus:v3.5.0', 'test', 'rules', 'trainpilot-operations-rules.test.yml')
operations = JSON.parse(File.read("#{root}/grafana/dashboards/trainpilot-operations.json"))
queries = operations.fetch('panels').flat_map do |panel|
  panel.fetch('targets').map { |target| target.fetch('expr').gsub('$instance', 'sim').gsub('$__rate_interval', '1m') }
end
docker.call('run', '--rm', '-i', '--entrypoint', '/bin/sh', 'prom/prometheus:v3.5.0',
            '-ec', 'while IFS= read -r expr; do /bin/promtool --experimental promql format "$expr" >/dev/null; done',
            input: queries.join("\n") + "\n")
puts "#{queries.length} operations dashboard PromQL expressions parsed"
name = "trainpilot-grafana-#{SecureRandom.hex(6)}"
password = SecureRandom.hex(16)
authorization = 'Basic ' + Base64.strict_encode64("admin:#{password}")
docker.call('run', '--rm', '-d', '--name', name, '-p', '127.0.0.1::3000',
            '-e', "GF_SECURITY_ADMIN_PASSWORD=#{password}", '-e', 'GF_AUTH_ANONYMOUS_ENABLED=false',
            '-e', 'GF_USERS_ALLOW_SIGN_UP=false',
            '-v', "#{root}/grafana/provisioning:/etc/grafana/provisioning:ro",
            '-v', "#{root}/grafana/dashboards:/var/lib/grafana/dashboards/trainpilot:ro",
            'grafana/grafana:11.6.0')
begin
  base = 'http://' + docker.call('port', name, '3000/tcp').lines.first.strip
  get = lambda do |path|
    uri = URI(base + path)
    request = Net::HTTP::Get.new(uri)
    request['Authorization'] = authorization
    response = Net::HTTP.start(uri.hostname, uri.port, open_timeout: 3, read_timeout: 3) { |http| http.request(request) }
    raise "Grafana HTTP #{response.code}" unless response.is_a?(Net::HTTPSuccess)
    JSON.parse(response.body)
  end
  expected = Dir["#{root}/grafana/dashboards/*.json"].sort.map { |path| JSON.parse(File.read(path)) }
  deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + 50
  loop do
    begin
      raise 'Grafana database unavailable' unless get.call('/api/health')['database'] == 'ok'
      raise 'Prometheus datasource missing' unless get.call('/api/datasources/uid/trainpilot-prometheus')['type'] == 'prometheus'
      expected.each do |dashboard|
        loaded = get.call('/api/dashboards/uid/' + dashboard.fetch('uid'))
        raise 'Dashboard not provisioned' unless loaded.dig('meta', 'provisioned') == true
        raise 'Dashboard title mismatch' unless loaded.dig('dashboard', 'title') == dashboard['title']
        raise 'Dashboard panels mismatch' unless loaded.dig('dashboard', 'panels').length == dashboard['panels'].length
      end
      break
    rescue StandardError
      raise if Process.clock_gettime(Process::CLOCK_MONOTONIC) >= deadline
      sleep 0.5
    end
  end
  puts 'Prometheus config, operational alert tests and all provisioned Grafana dashboards OK'
rescue StandardError
  puts docker.call('logs', name)
  raise
ensure
  docker.call('rm', '-f', name)
end
