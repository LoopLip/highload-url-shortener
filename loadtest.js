import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate, Trend } from 'k6/metrics';
import { randomString } from 'https://jslib.k6.io/k6-utils/1.2.0/index.js';

// Custom metrics for detailed monitoring
const redirectDuration = new Trend('redirect_duration', true);
const createDuration = new Trend('create_duration', true);
const statsDuration = new Trend('stats_duration', true);
const redirectSuccessRate = new Rate('redirect_success_rate');
const createSuccessRate = new Rate('create_success_rate');

// Load test configuration: 100 virtual users for 30 seconds
export const options = {
  stages: [
    // Ramp-up: gradually increase load
    { duration: '10s', target: 50 },
    // Peak load: maximum concurrent users
    { duration: '20s', target: 100 },
    // Ramp-down: gradually decrease load
    { duration: '10s', target: 0 },
  ],
  thresholds: {
    // Overall success rate must be > 95%
    'http_req_failed': ['rate<0.05'],
    // 95% of requests must complete within 100ms
    'http_req_duration': ['p(95)<100'],
    // Redirect-specific thresholds (hot path)
    'redirect_duration': ['p(95)<50'],
    'redirect_success_rate': ['rate>0.98'],
    // Create-specific thresholds
    'create_duration': ['p(95)<200'],
    'create_success_rate': ['rate>0.95'],
  },
};

const BASE_URL = 'http://localhost:8080';

// Store short codes created during setup
let shortCodes = [];

// Setup: create test links before load test starts
export function setup() {
  console.log('Setting up test data...');
  
  // Create 10 test links
  for (let i = 0; i < 10; i++) {
    const payload = JSON.stringify({
      original_url: `https://example.com/test/page/${i}/${randomString(10)}`,
    });
    
    const params = {
      headers: {
        'Content-Type': 'application/json',
        'Idempotency-Key': `setup-key-${i}-${Date.now()}`,
      },
    };
    
    const res = http.post(`${BASE_URL}/api/v1/links`, payload, params);
    
    check(res, {
      'setup: link created successfully': (r) => r.status === 201,
    });
    
    if (res.status === 201) {
      const body = res.json();
      shortCodes.push(body.short_code);
    }
  }
  
  console.log(`Created ${shortCodes.length} test links`);
  
  return { shortCodes };
}

// Main test function: simulate realistic user behavior
export default function (data) {
  const codes = data.shortCodes;
  
  // Simulate different IPs to bypass per-IP rate limiting
  const fakeIP = `192.168.${Math.floor(Math.random() * 255)}.${Math.floor(Math.random() * 255)}`;
  
  // Randomly choose operation: 70% redirects, 20% stats, 10% creates
  const rand = Math.random();
  
  if (rand < 0.7 && codes.length > 0) {
    // REDIRECT: most common operation (hot path)
    const shortCode = codes[Math.floor(Math.random() * codes.length)];
    const res = http.get(`${BASE_URL}/${shortCode}`, { 
      redirects: 0,
      headers: { 'X-Forwarded-For': fakeIP },
      tags: { name: 'redirect' },
    });
    
    redirectDuration.add(res.timings.duration);
    redirectSuccessRate.add(res.status === 302);
    
    check(res, {
      'redirect: status is 302': (r) => r.status === 302,
      'redirect: has Location header': (r) => r.headers['Location'] !== undefined,
    });
    
  } else if (rand < 0.9 && codes.length > 0) {
    // STATS: get statistics for a link
    const shortCode = codes[Math.floor(Math.random() * codes.length)];
    const res = http.get(`${BASE_URL}/api/v1/links/${shortCode}/stats`, {
      headers: { 'X-Forwarded-For': fakeIP },
      tags: { name: 'stats' },
    });
    
    statsDuration.add(res.timings.duration);
    
    check(res, {
      'stats: status is 200': (r) => r.status === 200,
      'stats: has total_clicks': (r) => {
        const body = r.json();
        return body && typeof body.TotalClicks === 'number';
      },
    });
    
  } else {
    // CREATE: create a new short link
    const payload = JSON.stringify({
      original_url: `https://example.com/loadtest/${randomString(15)}`,
    });
    
    const params = {
      headers: {
        'Content-Type': 'application/json',
        'Idempotency-Key': `loadtest-${Date.now()}-${randomString(8)}`,
        'X-Forwarded-For': fakeIP,
      },
      tags: { name: 'create' },
    };
    
    const res = http.post(`${BASE_URL}/api/v1/links`, payload, params);
    
    createDuration.add(res.timings.duration);
    createSuccessRate.add(res.status === 201);
    
    check(res, {
      'create: status is 201': (r) => r.status === 201,
      'create: has short_code': (r) => {
        const body = r.json();
        return body && body.short_code && body.short_code.length > 0;
      },
    });
  }
  
  // Small pause between iterations (10ms)
  sleep(0.01);
}

// Teardown: cleanup after test (optional)
export function teardown(data) {
  console.log('Load test completed');
  console.log(`Tested ${data.shortCodes.length} short codes`);
}