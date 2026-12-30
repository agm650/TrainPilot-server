#!/usr/bin/env ruby
# Exercise optional log collection with a private dccd simulator and database.
require 'base64'
require 'fileutils'
require 'json'
require 'net/http'
require 'open3'
require 'optparse'
require 'securerandom'
require 'set'
require 'socket'
require 'tmpdir'
require 'timeout'

def free_port
  socket = TCPServer.new('127.0.0.1', 0)
  socket.addr[1]
ensure
  socket&.close
end

def wait_for(description, timeout = 90)
  deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + timeout
  loop do
    begin
      result = yield
      return result if result && result != []
    rescue IOError, SystemCallError, Timeout::Error, JSON::ParserError
      # Startup and restart can temporarily make HTTP and files unavailable.
    end
    raise "timeout: #{description}" if Process.clock_gettime(Process::CLOCK_MONOTONIC) >= deadline
    sleep 0.5
  end
end

def request(base, path, method: 'GET', body: nil, authorization: nil)
  uri = URI(base + path)
  message = Net::HTTPGenericRequest.new(method, !body.nil?, true, uri.request_uri)
  message['Content-Type'] = 'application/json'
  message['Authorization'] = authorization if authorization
  message.body = JSON.generate(body) unless body.nil?
  response = Net::HTTP.start(uri.hostname, uri.port, open_timeout: 5, read_timeout: 5) { |http| http.request(message) }
  [response.code.to_i, response.body.to_s.empty? ? nil : JSON.parse(response.body)]
end

options = {}
OptionParser.new do |parser|
  parser.banner = 'Usage: check-log-collection.rb --dccd /absolute/path/to/dccd'
  parser.on('--dccd PATH') { |path| options[:dccd] = File.expand_path(path) }
end.parse!
abort '--dccd is required' unless options[:dccd]
root = File.expand_path('..', __dir__)

Dir.mktmpdir('tp-logs-') do |directory|
  logs = File.join(directory, 'logs')
  Dir.mkdir(logs, 0750)
  logfile = File.join(logs, 'dccd.log')
  project = "trainpilot-logs-#{SecureRandom.hex(6)}"
  password = SecureRandom.hex(16)
  environment = {
    'TRAINPILOT_LOG_DIR' => logs, 'TRAINPILOT_INSTANCE' => project,
    'TRAINPILOT_GRAFANA_PASSWORD' => password, 'TRAINPILOT_GRAFANA_PORT' => free_port.to_s,
    'TRAINPILOT_LOG_BUFFER_LIMIT' => '4M'
  }
  grafana = 'http://127.0.0.1:' + environment.fetch('TRAINPILOT_GRAFANA_PORT')
  admin = 'Basic ' + Base64.strict_encode64("admin:#{password}")
  compose = lambda do |*args|
    command = ['docker', 'compose', '-p', project, '-f', "#{root}/monitoring/docker-compose.yml",
               '-f', "#{root}/monitoring/logs.compose.yml", *args]
    pid = Process.spawn(environment, *command)
    begin
      _, status = Timeout.timeout(180) { Process.wait2(pid) }
      raise "Compose #{args.first} failed" unless status.success?
    rescue Timeout::Error
      Process.kill('KILL', pid)
      Process.wait(pid)
      raise
    end
  end
  port = free_port
  api = "http://127.0.0.1:#{port}"
  config = JSON.parse(File.read("#{root}/deploy/config.production.json"))
  config['http'] = { 'listen' => "127.0.0.1:#{port}" }
  config['station'] = { 'driver' => 'simulator' }
  config['logging'] = { 'file' => logfile, 'format' => 'json', 'level' => 'info' }
  config['admin']['socket'] = File.join(directory, 'admin.sock')
  config['database']['path'] = File.join(directory, 'state.db')
  config_path = File.join(directory, 'config.json')
  File.write(config_path, JSON.generate(config))
  server = nil
  start = (Time.now.to_r * 1_000_000_000).to_i - 10_000_000_000
  selector = %({service="trainpilot",instance="#{project}"})
  query = lambda do |expression|
    params = URI.encode_www_form('query' => expression, 'start' => start.to_s,
                                 'end' => (Time.now.to_r * 1_000_000_000).to_i.to_s, 'limit' => '5000')
    status, response = request(grafana, '/api/datasources/proxy/uid/trainpilot-loki/loki/api/v1/query_range?' + params,
                               authorization: admin)
    # Loki may be starting or restarting.
    next [] unless status == 200
    raise 'Loki query failed' unless response['status'] == 'success'
    response.fetch('data').fetch('result')
  end
  local_records = lambda do
    File.readlines(logfile).select { |line| line.start_with?('{') }.map { |line| JSON.parse(line) }
  end
  token = nil
  command = lambda do |operation|
    previous = local_records.call.map { |record| record['operation_id'] }.to_set
    status, = if operation == 'emergency_stop'
                request(api, '/api/v1/emergency-stop', method: 'POST', authorization: token)
              else
                request(api, '/api/v1/track-power', method: 'PUT', body: { 'enabled' => false }, authorization: token)
              end
    raise "Safety command HTTP #{status}" unless status == 204
    raise 'Readiness failed' unless request(api, '/readyz') == [200, { 'status' => 'ready' }]
    wait_for("local #{operation}", 10) do
      record = local_records.call.find do |item|
        !previous.include?(item['operation_id']) && item['component'] == 'control' &&
          item['operation'] == operation && item['phase'] == 'result' && item['result'] == 'success'
      end
      record && record.fetch('operation_id')
    end
  end
  correlated = lambda do |operation_id|
    seen = Set.new
    query.call(selector + %( | json | operation_id="#{operation_id}")).each do |stream|
      stream.fetch('values').each do |_, line|
        record = JSON.parse(line)
        raise 'Wrong correlation identifier' unless record['operation_id'] == operation_id
        seen.add([record['component'], record['phase']])
      end
    end
    %w[api control station].product(%w[requested result]).all? { |pair| seen.include?(pair) }
  end

  File.open(File.join(directory, 'console.log'), 'w') do |console|
    begin
      compose.call('up', '-d', '--no-deps', 'loki', 'fluent-bit', 'grafana')
      server = Process.spawn(options[:dccd], 'serve', '--config', config_path, out: console, err: console, chdir: directory)
      wait_for('simulator readiness', 20) { request(api, '/readyz')[0] == 200 && File.socket?(config['admin']['socket']) }
      raise 'Expected simulator' unless request(api, '/api/v1/system/info')[1].dig('station', 'driver') == 'simulator'
      _, status = Open3.capture2(options[:dccd], 'user', 'bootstrap', '--socket', config['admin']['socket'],
                                '--username', 'log-demo', '--role', 'administrator', '--password-stdin',
                                stdin_data: password + "\n", err: console)
      raise 'Bootstrap failed' unless status.success?
      status, pair = request(api, '/api/v1/auth/login', method: 'POST',
                             body: { 'username' => 'log-demo', 'password' => password, 'clientId' => 'log-demo' })
      raise 'Login failed' unless status == 200
      token = 'Bearer ' + pair.fetch('accessToken')
      wait_for('Grafana Loki datasource') do
        status, datasource = request(grafana, '/api/datasources/uid/trainpilot-loki', authorization: admin)
        status == 200 && datasource['type'] == 'loki'
      end
      status, = request(grafana, '/api/datasources/uid/trainpilot-loki')
      raise 'Unauthenticated datasource access' unless [401, 403].include?(status)
      first = command.call('emergency_stop')
      wait_for('correlated STOP in Grafana') { correlated.call(first) }
      streams = query.call(selector + %( |= "#{first}"))
      raise 'Missing streams' if streams.empty?
      streams.each do |stream|
        raise 'Unexpected labels' unless stream.fetch('stream').keys.sort == %w[component instance level service]
        stream.fetch('values').each do |_, line|
          record = JSON.parse(line)
          fields = %w[time level component operation phase result reason duration_ms operation_id version commit]
          puts JSON.generate(record.select { |key, _| fields.include?(key) })
        end
      end
      puts 'Grafana: API, control and station STOP phases, four bounded labels'
      compose.call('stop', 'loki')
      outage = command.call('emergency_stop')
      off = command.call('track_power_off')
      sleep 3
      compose.call('stop', '-t', '5', 'fluent-bit')
      stopped = command.call('emergency_stop')
      command.call('track_power_off')
      compose.call('start', 'loki', 'fluent-bit')
      [outage, off, stopped].each do |id|
        wait_for('log replay after outage/collector restart', 120) { correlated.call(id) }
      end
      puts 'Loki and collector stopped: STOP/OFF and readiness succeeded; backlog recovered'
      File.rename(logfile, File.join(logs, 'dccd.log.1'))
      Process.kill('HUP', server)
      wait_for('SIGHUP log reopen', 10) { File.exist?(logfile) }
      rotated = command.call('emergency_stop')
      wait_for('rotated log in Grafana') { correlated.call(rotated) }
      puts 'Rotation: SIGHUP reopened file and collector followed new inode'
      compose.call('stop', 'loki')
      marker = SecureRandom.hex(16)
      8.times do |batch|
        File.open(logfile, 'a') do |output|
          160.times do |index|
            output.puts JSON.generate('time' => 'demo', 'msg' => 'synthetic saturation probe',
                                      'level' => 'unbounded-level', 'component' => 'unbounded-component',
                                      'probe' => marker, 'batch' => batch, 'index' => index, 'padding' => 'x' * 8192)
          end
        end
        sleep 1.2
      end
      command.call('emergency_stop')
      command.call('track_power_off')
      compose.call('start', 'loki')
      recovered = command.call('emergency_stop')
      wait_for('STOP after saturation', 120) { correlated.call(recovered) }
      streams = wait_for('remaining saturation backlog', 120) { query.call(selector + %( |= "#{marker}")) }
      raise 'Bounded buffer did not evict records' unless streams.sum { |stream| stream.fetch('values').length } < 1280
      streams.each do |stream|
        raise 'Unbounded labels' unless stream['stream']['level'] == 'other' && stream['stream']['component'] == 'other'
      end
      puts 'Saturation: bounded backlog lost old records, label fallback, STOP/OFF and readiness succeeded'
    rescue StandardError
      compose.call('logs', '--tail', '80')
      raise
    ensure
      if server
        begin
          Process.kill('TERM', server)
          begin
            Timeout.timeout(15) { Process.wait(server) }
          rescue Timeout::Error
            Process.kill('KILL', server)
            Process.wait(server)
          end
        rescue Errno::ESRCH, Errno::ECHILD
          # The simulator may already have exited after a failed startup.
        end
      end
      compose.call('down', '-v')
    end
  end
end
