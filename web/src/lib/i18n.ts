// Vietnamese UI support. The dashboard has no per-string i18n layer, so this
// module translates rendered text/attributes through a phrase dictionary and
// re-applies on DOM changes. Keys stay English so switching back is lossless.
// shortcut: exact/phrase match only (no plural or interpolation); move to t() calls if the UI is ever refactored.
import { VI_EXTRA } from './i18n.vi'

export type Lang = 'en' | 'vi'

const STORAGE_KEY = 'dbusvn-lang'
const TRANSLATED_ATTRS = ['placeholder', 'title', 'aria-label', 'alt'] as const
type TranslatedAttr = (typeof TRANSLATED_ATTRS)[number]

const VI: Record<string, string> = {
  // Navigation
  General: 'Chung',
  'Endpoint & Key': 'Endpoint & Khóa',
  Providers: 'Nhà cung cấp',
  'Combo & Vision Adapter': 'Combo & Bộ chuyển Vision',
  Usage: 'Sử dụng',
  'Quota Tracker': 'Theo dõi hạn mức',
  'CLI Tools': 'Công cụ CLI',
  'Advanced Features': 'Tính năng nâng cao',
  Playground: 'Sân chơi',
  'Chaos Mode': 'Chế độ Chaos',
  'Token Saver': 'Tiết kiệm token',
  Models: 'Mô hình',
  Security: 'Bảo mật',
  Persona: 'Tính cách',
  Plans: 'Gói',
  System: 'Hệ thống',
  'Media Providers': 'Nhà cung cấp đa phương tiện',
  Embedding: 'Embedding',
  'Text to Image': 'Văn bản thành ảnh',
  'Text To Speech': 'Văn bản thành giọng nói',
  'Speech To Text': 'Giọng nói thành văn bản',
  Video: 'Video',
  'System One': 'System One',
  'Web Fetch & Search': 'Tìm kiếm & tải web',
  'Proxy Pools': 'Nhóm proxy',
  'Model Breakers': 'Ngắt mạch mô hình',
  Skills: 'Kỹ năng',
  'Console Log': 'Nhật ký console',
  Settings: 'Cài đặt',
  Pinned: 'Đã ghim',
  Dashboard: 'Bảng điều khiển',
  'Agent Skills': 'Kỹ năng tác nhân',

  // Route descriptions
  Endpoint: 'Endpoint',
  'API endpoint configuration': 'Cấu hình endpoint API',
  'Configure CLI tools': 'Cấu hình công cụ CLI',
  'Manage your AI provider connections': 'Quản lý kết nối nhà cung cấp AI',
  Combos: 'Combo',
  'Model combos with fallback': 'Combo mô hình với dự phòng',
  'Usage & Analytics': 'Sử dụng & Phân tích',
  'Monitor your API usage, token consumption, and request logs':
    'Theo dõi mức dùng API, token tiêu thụ và nhật ký yêu cầu',
  'Track and manage your API quota limits': 'Theo dõi và quản lý giới hạn hạn mức API',
  'Compress prompts and outputs to save tokens': 'Nén prompt và đầu ra để tiết kiệm token',
  'Manage your Embedding providers': 'Quản lý nhà cung cấp Embedding',
  'Manage your Text to Image providers': 'Quản lý nhà cung cấp văn bản thành ảnh',
  'Manage your Text To Speech providers': 'Quản lý nhà cung cấp văn bản thành giọng nói',
  'Manage your Speech To Text providers': 'Quản lý nhà cung cấp giọng nói thành văn bản',
  'Manage your Video providers': 'Quản lý nhà cung cấp video',
  'Configure web search and scrape tools': 'Cấu hình công cụ tìm kiếm và thu thập web',
  'Manage your proxy pool configurations': 'Quản lý cấu hình nhóm proxy',
  'Copy a link and paste to your AI to use Dbusvn Router — no install needed':
    'Sao chép liên kết và dán vào AI để dùng Dbusvn Router — không cần cài đặt',
  'Live server console output': 'Đầu ra console máy chủ trực tiếp',
  'Per-model system-prompt injection and Gemini safety bypass':
    'Chèn system prompt theo mô hình và bỏ qua an toàn Gemini',
  'Manage your preferences': 'Quản lý tùy chọn của bạn',
  'Encrypt provider credentials at rest and scan prompts before dispatch':
    'Mã hóa thông tin xác thực nhà cung cấp và quét prompt trước khi gửi',
  'Per-key quota plans and policy resolution': 'Gói hạn mức theo khóa và phân giải chính sách',
  Login: 'Đăng nhập',
  Authentication: 'Xác thực',

  // Top bar / menu / modals
  Search: 'Tìm kiếm',
  'Open search': 'Mở tìm kiếm',
  'Search models, providers, pages and settings (Ctrl+K)':
    'Tìm mô hình, nhà cung cấp, trang và cài đặt (Ctrl+K)',
  Notifications: 'Thông báo',
  'Mark all read': 'Đánh dấu đã đọc tất cả',
  "You're all caught up": 'Bạn đã xem hết thông báo',
  'Toggle menu': 'Bật/tắt menu',
  'Account and display options': 'Tùy chọn tài khoản và hiển thị',
  Donate: 'Ủng hộ',
  'Install App': 'Cài đặt ứng dụng',
  'Switch to light mode': 'Chuyển sang chế độ sáng',
  'Switch to dark mode': 'Chuyển sang chế độ tối',
  'Change Log': 'Nhật ký thay đổi',
  Logout: 'Đăng xuất',
  'Support Dbusvn Router': 'Ủng hộ Dbusvn Router',
  'GitHub Repository': 'Kho GitHub',
  'Star & contribute on GitHub': 'Star & đóng góp trên GitHub',
  'Releases & Updates': 'Phát hành & Cập nhật',
  'Latest releases & changelog': 'Bản phát hành mới & nhật ký thay đổi',
  'Telegram Group': 'Nhóm Telegram',
  'Release notes, questions, provider issues':
    'Ghi chú phát hành, câu hỏi, sự cố nhà cung cấp',
  'Login is not required': 'Không yêu cầu đăng nhập',
  'Require login': 'Yêu cầu đăng nhập',
  'Got it': 'Đã hiểu',
  'Close background': 'Đóng nền',
  'Close menu backdrop': 'Đóng nền menu',
  'Close the preview panel': 'Đóng bảng xem trước',

  // Common actions
  Close: 'Đóng',
  Cancel: 'Hủy',
  Save: 'Lưu',
  'Save Changes': 'Lưu thay đổi',
  'Save Policy': 'Lưu chính sách',
  Saved: 'Đã lưu',
  'Saved.': 'Đã lưu.',
  'Settings Saved!': 'Đã lưu cài đặt!',
  Add: 'Thêm',
  'Add Model': 'Thêm mô hình',
  'Add header': 'Thêm header',
  'Add field': 'Thêm trường',
  'Add pattern': 'Thêm mẫu',
  'Add rule': 'Thêm quy tắc',
  Edit: 'Sửa',
  Delete: 'Xóa',
  Remove: 'Gỡ bỏ',
  Back: 'Quay lại',
  Next: 'Tiếp',
  Previous: 'Trước',
  'Next page': 'Trang sau',
  'Previous page': 'Trang trước',
  Retry: 'Thử lại',
  Refresh: 'Làm mới',
  'Refresh now': 'Làm mới ngay',
  Reset: 'Đặt lại',
  Copy: 'Sao chép',
  'Copied!': 'Đã sao chép!',
  'Copy URL': 'Sao chép URL',
  'Copy key': 'Sao chép khóa',
  'Copy Model ID': 'Sao chép ID mô hình',
  'Copy Prompt': 'Sao chép prompt',
  'Copy command': 'Sao chép lệnh',
  'Copy combo name': 'Sao chép tên combo',
  'Copy install command': 'Sao chép lệnh cài đặt',
  'Copy visible lines': 'Sao chép các dòng hiển thị',
  'Copy Request ID': 'Sao chép ID yêu cầu',
  'Copy Error Message': 'Sao chép thông báo lỗi',
  'Copy Account': 'Sao chép tài khoản',
  Done: 'Xong',
  Confirm: 'Xác nhận',
  Continue: 'Tiếp tục',
  Create: 'Tạo',
  'Create Key': 'Tạo khóa',
  'Create API Key': 'Tạo khóa API',
  'Create password': 'Tạo mật khẩu',
  'Create Combo': 'Tạo combo',
  'Create a proxy pool entry, then assign it to connections.':
    'Tạo mục nhóm proxy, sau đó gán cho các kết nối.',
  'Create your first API key to get started':
    'Tạo khóa API đầu tiên để bắt đầu',
  'Create one at My Profile → API Tokens with':
    'Tạo một khóa tại Hồ sơ → API Tokens với',
  Enable: 'Bật',
  Disable: 'Tắt',
  Enabled: 'Đã bật',
  Disabled: 'Đã tắt',
  Active: 'Đang hoạt động',
  Inactive: 'Không hoạt động',
  Connected: 'Đã kết nối',
  'Not connected': 'Chưa kết nối',
  Ready: 'Sẵn sàng',
  'Loading...': 'Đang tải...',
  'Loading…': 'Đang tải…',
  Saving: 'Đang lưu...',
  'Saving...': 'Đang lưu...',
  'Creating...': 'Đang tạo...',
  'Creating…': 'Đang tạo…',
  'Setting up...': 'Đang thiết lập...',
  'Setting password...': 'Đang đặt mật khẩu...',
  'Logging in...': 'Đang đăng nhập...',
  'Connecting…': 'Đang kết nối…',
  'Fetching models': 'Đang tải mô hình',
  'Loading models…': 'Đang tải mô hình…',
  'Loading plans…': 'Đang tải gói…',
  'Checking availability…': 'Đang kiểm tra khả dụng…',
  Off: 'Tắt',
  On: 'Bật',
  Yes: 'Có',
  No: 'Không',
  All: 'Tất cả',
  None: 'Không có',
  Auto: 'Tự động',
  Default: 'Mặc định',
  Custom: 'Tùy chỉnh',
  Advanced: 'Nâng cao',
  'Advanced settings': 'Cài đặt nâng cao',
  Name: 'Tên',
  Model: 'Mô hình',
  Prefix: 'Tiền tố',
  Suffix: 'Hậu tố',
  Status: 'Trạng thái',
  State: 'Trạng thái',
  Scope: 'Phạm vi',
  Action: 'Hành động',
  Actions: 'Hành động',
  Account: 'Tài khoản',
  Prompt: 'Prompt',
  Provider: 'Nhà cung cấp',
  Requests: 'Yêu cầu',
  Tokens: 'Token',
  Input: 'Đầu vào',
  Output: 'Đầu ra',
  Key: 'Khóa',
  Keys: 'Khóa',
  Mode: 'Chế độ',
  Priority: 'Ưu tiên',
  Plan: 'Gói',
  Proxy: 'Proxy',
  Region: 'Khu vực',
  Duration: 'Thời lượng',
  Example: 'Ví dụ',
  Error: 'Lỗi',

  // Login / setup wizard
  'Welcome to Dbusvn Router. Set a dashboard password to finish setup.':
    'Chào mừng đến với Dbusvn Router. Đặt mật khẩu bảng điều khiển để hoàn tất thiết lập.',
  'New password': 'Mật khẩu mới',
  'Confirm password': 'Xác nhận mật khẩu',
  'Repeat the password': 'Nhập lại mật khẩu',
  'At least 8 characters': 'Ít nhất 8 ký tự',
  'Step 1 of 2. This is accepted from the local machine only, while no password is stored.':
    'Bước 1/2. Chỉ chấp nhận từ máy cục bộ khi chưa lưu mật khẩu.',
  'Skip — keep the default password (123456)': 'Bỏ qua — giữ mật khẩu mặc định (123456)',
  'Skipping...': 'Đang bỏ qua...',
  'How will this gateway be used?': 'Cổng này sẽ được sử dụng thế nào?',
  'Usage mode': 'Chế độ sử dụng',
  Personal: 'Cá nhân',
  'Advanced / sharing keys': 'Nâng cao / chia sẻ khóa',
  'Just me. Plans, budgets and prompt presets are hidden from the sidebar — fewer surfaces to think about. Nothing is removed.':
    'Chỉ mình tôi. Gói, ngân sách và preset prompt được ẩn khỏi thanh bên — ít thứ phải nghĩ hơn. Không có gì bị xóa.',
  'Keys for other people. Plans, per-key budgets, usage export and prompt presets are on.':
    'Khóa cho người khác. Gói, ngân sách theo khóa, xuất sử dụng và preset prompt được bật.',
  'Step 2 of 2. You can change this later in Settings → Sidebar.':
    'Bước 2/2. Bạn có thể thay đổi sau trong Cài đặt → Thanh bên.',
  'Set a new password before accessing the dashboard remotely.':
    'Đặt mật khẩu mới trước khi truy cập bảng điều khiển từ xa.',
  'Set password': 'Đặt mật khẩu',
  Password: 'Mật khẩu',
  'Two-factor code': 'Mã xác thực 2 lớp',
  '6-digit code or backup code': 'Mã 6 chữ số hoặc mã dự phòng',
  'Locked. Retry in': 'Đã khóa. Thử lại sau',
  'Default password is': 'Mật khẩu mặc định là',
  'Security risk: no password set. You will be asked to set one when logging in remotely.':
    'Rủi ro bảo mật: chưa đặt mật khẩu. Bạn sẽ được yêu cầu đặt mật khẩu khi đăng nhập từ xa.',
  'Enter new password': 'Nhập mật khẩu mới',
  'Enter password': 'Nhập mật khẩu',
  'Enter your password to access the dashboard': 'Nhập mật khẩu để truy cập bảng điều khiển',
  'Sign in with SAML 2.0 Single Sign-On': 'Đăng nhập bằng SAML 2.0 Single Sign-On',
  'Sign in with your OIDC provider to access the dashboard':
    'Đăng nhập bằng nhà cung cấp OIDC để truy cập bảng điều khiển',
  'Sign in with OIDC': 'Đăng nhập bằng OIDC',
  'Sign in with SAML SSO': 'Đăng nhập bằng SAML SSO',
  'Show password': 'Hiện mật khẩu',
  'Hide password': 'Ẩn mật khẩu',

  // Endpoint
  'API Endpoint': 'Endpoint API',
  'Direct, secure connection points to your local AI router':
    'Điểm kết nối trực tiếp, an toàn tới bộ định tuyến AI cục bộ',
  'Local actions': 'Tác vụ cục bộ',
  Local: 'Cục bộ',
  'Hide URL': 'Ẩn URL',
  'Show URL': 'Hiện URL',
  'API key': 'Khóa API',
  'API Key': 'Khóa API',
  'API Keys': 'Khóa API',

  // Settings & Profile
  'Settings & Profile': 'Cài đặt & Hồ sơ',
  'System configuration, authentication credentials, and local data storage':
    'Cấu hình hệ thống, thông tin xác thực và lưu trữ dữ liệu cục bộ',
  'Runtime Storage': 'Lưu trữ runtime',
  'Server managed': 'Máy chủ quản lý',
  'Default Database Location': 'Vị trí cơ sở dữ liệu mặc định',
  'Backups are dashboard-data payloads, not a byte-for-byte copy of the live SQLite file.':
    'Bản sao lưu là dữ liệu bảng điều khiển, không phải bản sao từng byte của tệp SQLite đang chạy.',
  'Download Backup': 'Tải bản sao lưu',
  'Import Backup': 'Nhập bản sao lưu',
  'Security & Password': 'Bảo mật & Mật khẩu',
  'Require a password': 'Yêu cầu mật khẩu',
  'Require a password for the dashboard': 'Yêu cầu mật khẩu cho bảng điều khiển',
  'Session Timeout': 'Thời gian hết phiên',
  '15 Minutes': '15 phút',
  '1 Hour': '1 giờ',
  '24 Hours': '24 giờ',
  '7 Days': '7 ngày',
  'Never (Stay signed in)': 'Không bao giờ (Giữ đăng nhập)',
  'Current Password': 'Mật khẩu hiện tại',
  'New Password': 'Mật khẩu mới',
  'Confirm New Password': 'Xác nhận mật khẩu mới',
  'Observability & Storage Retention': 'Khả năng quan sát & Lưu giữ dữ liệu',
  'Manage real-time request logging, retention limits, and storage compaction for diagnostic tables.':
    'Quản lý ghi log yêu cầu thời gian thực, giới hạn lưu giữ và nén lưu trữ cho bảng chẩn đoán.',
  'Observability Mode': 'Chế độ quan sát',
  'Full (Record all requests)': 'Đầy đủ (Ghi mọi yêu cầu)',
  'Errors Only (Diagnostics only)': 'Chỉ lỗi (Chỉ chẩn đoán)',
  'Off (Zero-Trace / Headless)': 'Tắt (Không dấu vết / Headless)',
  'Diagnostics Retention': 'Lưu giữ chẩn đoán',
  '1 Day (STB / Low-Memory)': '1 ngày (STB / Ít bộ nhớ)',
  '3 Days': '3 ngày',
  '7 Days (Recommended)': '7 ngày (Khuyến nghị)',
  '14 Days': '14 ngày',
  '30 Days': '30 ngày',
  Unlimited: 'Không giới hạn',
  'Max Request Records': 'Số bản ghi yêu cầu tối đa',
  'Usage Ledger Retention': 'Lưu giữ sổ sử dụng',
  'Off (Keep Forever, Recommended)': 'Tắt (Giữ mãi, Khuyến nghị)',
  '90 Days': '90 ngày',
  '180 Days': '180 ngày',
  '365 Days (1 Year)': '365 ngày (1 năm)',
  'Database File Size:': 'Kích thước tệp cơ sở dữ liệu:',
  'Request Details:': 'Chi tiết yêu cầu:',
  'Usage Ledger:': 'Sổ sử dụng:',
  'Reclaimable:': 'Có thể thu hồi:',
  'Gateway Process': 'Tiến trình cổng',
  'Global System Prompt & Anti-Poisoning': 'System Prompt toàn cục & Chống nhiễm độc',
  'Load Anti-Poisoning Preset': 'Tải preset chống nhiễm độc',
  Display: 'Hiển thị',
  'Unit abbreviation': 'Viết tắt đơn vị',
  'Large numbers as 亿/万 (zh) or M/B (en); off → full numbers':
    'Số lớn dạng 亿/万 (zh) hoặc M/B (en); tắt → số đầy đủ',
  'Provider card toggle': 'Bật/tắt thẻ nhà cung cấp',
  'Provider card toggle persistence': 'Lưu trạng thái thẻ nhà cung cấp',
  'Pinned entries': 'Mục đã ghim',
  'Collapse to icons': 'Thu gọn thành biểu tượng',
  'Animation level': 'Mức hoạt ảnh',
  Currency: 'Tiền tệ',
  'Display currency': 'Tiền tệ hiển thị',
  'Show USD next to the converted amount': 'Hiển thị USD cạnh số tiền quy đổi',
  'Rates — one USD in each currency': 'Tỷ giá — một USD theo từng loại tiền',
  'Update currency': 'Cập nhật tiền tệ',
  'Unsaved changes': 'Thay đổi chưa lưu',
  'At least 6 characters': 'Ít nhất 6 ký tự',
  'Re-enter new password': 'Nhập lại mật khẩu mới',
  'Identity and invariants read before anything else.':
    'Danh tính và bất biến được đọc trước mọi thứ khác.',
  'Constraints the model must hold after reading user content.':
    'Ràng buộc mô hình phải tuân thủ sau khi đọc nội dung người dùng.',
  'Enter password to authorize': 'Nhập mật khẩu để xác thực',
  'Enable Observability': 'Bật khả năng quan sát',
  'Enable Global System Prompt': 'Bật System Prompt toàn cục',
  'Dashboard password': 'Mật khẩu bảng điều khiển',
  'System Control': 'Điều khiển hệ thống',
  'Local Mode & Gateway Configuration': 'Chế độ cục bộ & Cấu hình cổng',
  'Manage persistent SQLite state, master auth credentials, and load routing algorithms.':
    'Quản lý trạng thái SQLite bền vững, thông tin xác thực chính và thuật toán định tuyến.',
  'Save System State': 'Lưu trạng thái hệ thống',
  'SQLite WAL • Configurable with DB_PATH or DATA_DIR':
    'SQLite WAL • Có thể cấu hình bằng DB_PATH hoặc DATA_DIR',
  'Routing Strategy & Token Saver': 'Chiến lược định tuyến & Tiết kiệm token',
  'Active Engine': 'Bộ máy đang hoạt động',
  'RTK Compression': 'Nén RTK',
  '60-80% Savings': 'Tiết kiệm 60-80%',
  'Filters repetitive CLI, build, and git output':
    'Lọc đầu ra CLI, build và git lặp lại',
  'Caveman Terse Output': 'Đầu ra ngắn gọn Caveman',
  'Instructs model to reply in concise, zero-filler language':
    'Hướng dẫn mô hình trả lời ngắn gọn, không rườm rà',
  'Ponytail Code Style': 'Phong cách mã Ponytail',
  'Enforces pragmatic, minimal boilerplate code style':
    'Áp dụng phong cách mã thực dụng, ít boilerplate',
  'I have ADHD (Action-First)': 'Tôi có ADHD (Hành động trước)',
  'Action-first output: command/code first, bounded steps, no fluff':
    'Đầu ra hành động trước: lệnh/mã trước, các bước có giới hạn, không lan man',
  'Security & Master Access': 'Bảo mật & Truy cập chính',
  'Require API Key:': 'Yêu cầu khóa API:',
  'When enabled, client requests to': 'Khi bật, yêu cầu từ máy khách tới',
  'must provide a valid Bearer token from the CLI & Remote Access table.':
    'phải cung cấp Bearer token hợp lệ từ bảng CLI & Truy cập từ xa.',
  'Failover Health Cache Reset': 'Đặt lại bộ nhớ đệm sức khỏe dự phòng',
  'Reset Cooldown': 'Đặt lại thời gian chờ',
  'Model Health': 'Sức khỏe mô hình',
  'System Status': 'Trạng thái hệ thống',
  'CLI & IDE Tools': 'Công cụ CLI & IDE',
  'CLI Agents': 'Tác nhân CLI',
  'API Key Created': 'Đã tạo khóa API',
  'API Token': 'Token API',
  'API Tokens': 'Token API',
  'Key Name': 'Tên khóa',
  'Key name': 'Tên khóa',
  'Model ID': 'ID mô hình',
  'Model id': 'ID mô hình',
  'Base URL': 'URL gốc',
  'Context window': 'Cửa sổ ngữ cảnh',
  'Custom headers': 'Header tùy chỉnh',
  'Custom Headers': 'Header tùy chỉnh',
  'Custom Headers JSON': 'JSON header tùy chỉnh',
  Connection: 'Kết nối',
  Connections: 'Kết nối',
  'Connection name': 'Tên kết nối',
  'Add Connection': 'Thêm kết nối',
  'Edit Connection': 'Sửa kết nối',
  'Add Custom Provider': 'Thêm nhà cung cấp tùy chỉnh',
  'Add Provider from Link': 'Thêm nhà cung cấp từ liên kết',
  'Back to Providers': 'Quay lại Nhà cung cấp',
  'No connections': 'Chưa có kết nối',
  'No key configured': 'Chưa cấu hình khóa',
  'No models': 'Chưa có mô hình',
  'No models found': 'Không tìm thấy mô hình',
  'No models match the current search and filters.':
    'Không có mô hình nào khớp tìm kiếm và bộ lọc hiện tại.',
  'Search models': 'Tìm mô hình',
  'Search models by id': 'Tìm mô hình theo id',
  'Search combos': 'Tìm combo',
  'Search keys': 'Tìm khóa',
  'Search presets': 'Tìm preset',
  'Search presets…': 'Tìm preset…',
  'Search console log lines': 'Tìm dòng nhật ký console',
  'Clear search': 'Xóa tìm kiếm',
  'Clear the search': 'Xóa tìm kiếm',
  'Clear the search and filter': 'Xóa tìm kiếm và bộ lọc',
  'Clear filters': 'Xóa bộ lọc',
  'Clear all': 'Xóa tất cả',
  'All providers': 'Tất cả nhà cung cấp',
  'Filter models': 'Lọc mô hình',
  'Sort models': 'Sắp xếp mô hình',
  'Rows per page': 'Số dòng mỗi trang',
  Pagination: 'Phân trang',
  'Select page': 'Chọn trang',
  'Go to': 'Đến',
  'Go to page': 'Đến trang',
  'Move up': 'Di chuyển lên',
  'Move down': 'Di chuyển xuống',
  'Drag to reorder': 'Kéo để sắp xếp lại',
  'Reset order': 'Đặt lại thứ tự',
  'Combo Name': 'Tên combo',
  'Combo actions': 'Tác vụ combo',
  'Combo flow': 'Luồng combo',
  'Combo Member Attempt Cap': 'Giới hạn số lần thử thành viên combo',
  'Combo Routing Mode': 'Chế độ định tuyến combo',
  'Connection Fallback Strategy': 'Chiến lược dự phòng kết nối',
  'Connection Method': 'Phương thức kết nối',
  'Rotation Strategy': 'Chiến lược xoay vòng',
  'Round Robin': 'Xoay vòng',
  'Model response timeout in seconds': 'Thời gian chờ phản hồi mô hình (giây)',
  'Model to chat with': 'Mô hình để trò chuyện',
  'Model id to test': 'ID mô hình để kiểm tra',
  'Prompt to send': 'Prompt để gửi',
  'Prompt to test': 'Prompt để kiểm tra',
  'Test All': 'Kiểm tra tất cả',
  'Test match': 'Kiểm tra khớp',
  'Clear the selection': 'Bỏ chọn tất cả',
  'Select all visible models': 'Chọn tất cả mô hình hiển thị',
  'Select all keys': 'Chọn tất cả khóa',
  'Enable shown': 'Bật mục hiển thị',
  'Disable shown': 'Tắt mục hiển thị',
  'Disable dead models': 'Tắt mô hình chết',
  'Bulk Add': 'Thêm hàng loạt',
  'Add Models Manually': 'Thêm mô hình thủ công',
  'Visible': 'Hiển thị',
  'Recommended': 'Khuyến nghị',
  'Reasoning — Supports reasoning / thinking': 'Suy luận — Hỗ trợ suy luận / tư duy',
  'Reasoning — supports reasoning / thinking': 'Suy luận — Hỗ trợ suy luận / tư duy',
  'Vision — Supports image input': 'Thị giác — Hỗ trợ đầu vào hình ảnh',
  'Vision — supports image input': 'Thị giác — Hỗ trợ đầu vào hình ảnh',
  'Accepts image input': 'Chấp nhận đầu vào hình ảnh',
  'Supports reasoning / thinking': 'Hỗ trợ suy luận / tư duy',
  'Provider thinking mode': 'Chế độ tư duy nhà cung cấp',
  'Provider Type': 'Loại nhà cung cấp',
  'Provider topology map': 'Bản đồ cấu trúc nhà cung cấp',
  'Available Models': 'Mô hình khả dụng',
  'Total Requests': 'Tổng yêu cầu',
  'Cached Tokens': 'Token đã cache',
  'Creation Tokens': 'Token tạo mới',
  'Tokens Saved': 'Token tiết kiệm',
  'Cost Saved': 'Chi phí tiết kiệm',
  'Est. Cost': 'Chi phí ước tính',
  'Est. cost': 'Chi phí ước tính',
  'Total Cost': 'Tổng chi phí',
  'Cache Rate': 'Tỷ lệ cache',
  'Hit Rate': 'Tỷ lệ trúng',
  'Avg Speed': 'Tốc độ TB',
  'Avg Latency': 'Độ trễ TB',
  'Avg Duration': 'Thời lượng TB',
  'Avg TTFT': 'TTFT TB',
  'Avg Savings': 'Tiết kiệm TB',
  'Last Used': 'Dùng gần nhất',
  'Created': 'Đã tạo',
  'When': 'Khi nào',
  'Account ID': 'ID tài khoản',
  'Free tier': 'Gói miễn phí',
  'Refresh quota': 'Làm mới hạn mức',
  'Filter quota providers': 'Lọc nhà cung cấp hạn mức',
  'Compression engine': 'Bộ máy nén',
  'Compression Intensity': 'Cường độ nén',
  'Compression Analytics': 'Phân tích nén',
  'Cache Analytics': 'Phân tích cache',
  'Export JSON': 'Xuất JSON',
  'Export Keys': 'Xuất khóa',
  'Export CSV': 'Xuất CSV',
  'Download': 'Tải xuống',
  'Import log': 'Nhập log',
  'Import from files': 'Nhập từ tệp',
  'From URL': 'Từ URL',
  'From files': 'Từ tệp',
  'Add to the list': 'Thêm vào danh sách',
  'Presets': 'Preset',
  'Preset': 'Preset',
  'New preset': 'Preset mới',
  'Default document': 'Tài liệu mặc định',
  'Sample Presets:': 'Preset mẫu:',
  'Apply': 'Áp dụng',
  'Apply Proxy': 'Áp dụng proxy',
  'Apply Strategy': 'Áp dụng chiến lược',
  'Unbind': 'Bỏ gán',
  'Auth key': 'Khóa xác thực',
  'Client ID': 'Client ID',
  'Client Secret': 'Client Secret',
  'API Type': 'Loại API',
  'API Version': 'Phiên bản API',
  'API key in header': 'Khóa API trong header',
  'API Key Header': 'Header khóa API',
  'API Key / Token': 'Khóa API / Token',
  'API key (optional)': 'Khóa API (tùy chọn)',
  'Base URL (default https://gitlab.com)': 'URL gốc (mặc định https://gitlab.com)',
  'Proxy URL': 'URL proxy',
  'Proxy Pool': 'Nhóm proxy',
  'Supported': 'Được hỗ trợ',
  'Not configured': 'Chưa cấu hình',
  'Configure': 'Cấu hình',
  'Configuration': 'Cấu hình',
  'Chat Completions': 'Chat Completions',
  'Responses API': 'API Responses',
  'Default Model': 'Mô hình mặc định',
  'Budget': 'Ngân sách',
  'Budget period': 'Chu kỳ ngân sách',
  'Daily': 'Hàng ngày',
  'Weekly': 'Hàng tuần',
  'Monthly': 'Hàng tháng',
  'Hard cutoff': 'Cắt cứng',
  'Rate limits': 'Giới hạn tốc độ',
  'Subscription': 'Đăng ký',
  'Sponsored': 'Được tài trợ',
  'Most used': 'Dùng nhiều nhất',
  'Show': 'Hiện',
  'Hide': 'Ẩn',
  'View on GitHub': 'Xem trên GitHub',
  'Open': 'Mở',
  'Open in new tab': 'Mở trong tab mới',
  'Single': 'Đơn',
  'Simple': 'Đơn giản',
  'Bulk': 'Hàng loạt',
  'Reply view': 'Chế độ trả lời',
  'Conversation': 'Hội thoại',
  'Request JSON Template': 'Mẫu JSON yêu cầu',

  // Toasts / statuses
  'Online': 'Trực tuyến',
  'Offline': 'Ngoại tuyến',
  'Unknown': 'Không rõ',
  'Banned': 'Bị cấm',
  'Blocked': 'Bị chặn',
  'Cooling': 'Đang nguội',
  'Queued': 'Đang xếp hàng',
  'Success': 'Thành công',
  'Failed': 'Thất bại',
  'Warning': 'Cảnh báo',
  'Info': 'Thông tin',

  // Extra common labels
  Clear: 'Xóa',
  Language: 'Ngôn ngữ',
  'Auto-refresh': 'Tự động làm mới',
  'Claim a ZCode plan': 'Nhận gói ZCode',
  'Delete connection': 'Xóa kết nối',
  'Disable Tailscale': 'Tắt Tailscale',
  'Edit connection': 'Sửa kết nối',
  'Fit View': 'Vừa khung hình',
  'MiniMax Code daily check-in': 'Điểm danh hàng ngày MiniMax Code',
  Prev: 'Trước',
  'Redeem a GLM reset card': 'Đổi thẻ đặt lại GLM',
  'Remove model': 'Gỡ mô hình',
  Request: 'Yêu cầu',
  Restart: 'Khởi động lại',
  Share: 'Chia sẻ',
  Tunnel: 'Tunnel',
  'Zoom In': 'Phóng to',
  'Zoom Out': 'Thu nhỏ',
  'or just': 'hoặc chỉ',
  recommended: 'khuyến nghị',
  'Delete policy': 'Xóa chính sách',
  'Close modal': 'Đóng hộp thoại',
  'Close policy dialog': 'Đóng hộp thoại chính sách',
  'Close tunnel settings': 'Đóng cài đặt tunnel',
  'Connect Kiro': 'Kết nối Kiro',
  Costs: 'Chi phí',
  'Create Token': 'Tạo token',
  'Create keys': 'Tạo khóa',
  'Dismiss notification': 'Bỏ qua thông báo',
  'Drop a share file': 'Thả tệp chia sẻ',
  'Expand usage details': 'Mở rộng chi tiết sử dụng',
  'Expiry date and time': 'Ngày giờ hết hạn',
  'Expose path': 'Đường dẫn công khai',
  'Filter accounts by status': 'Lọc tài khoản theo trạng thái',
  'Filter bindings': 'Lọc liên kết',
  'Filter by state': 'Lọc theo trạng thái',
  'Filter presets': 'Lọc preset',
  'Get API Key': 'Lấy khóa API',
  'Get API Key →': 'Lấy khóa API →',
  'Get token →': 'Lấy token →',
  Guardrails: 'Hàng rào bảo vệ',
  'Hide unused tunnel rows': 'Ẩn các dòng tunnel không dùng',
  'How to generate API token:': 'Cách tạo token API:',
  'Ignore rate limit': 'Bỏ qua giới hạn tốc độ',
  'In Tokens': 'Token vào',
  'Jailbreak — Uncensored / unrestricted': 'Jailbreak — Không kiểm duyệt / không giới hạn',
  'Lifetime token quota': 'Hạn mức token trọn đời',
  'Manual Config': 'Cấu hình thủ công',
  'Model publishers': 'Nhà phát hành mô hình',
  'Name availability': 'Khả dụng tên',
  New: 'Mới',
  'No authentication required': 'Không yêu cầu xác thực',
  'No preset matches.': 'Không có preset nào khớp.',
  'No usage recorded for this period.': 'Không có dữ liệu sử dụng trong kỳ này.',
  'None (direct)': 'Không (trực tiếp)',
  'One-Click Environment Setup': 'Thiết lập môi trường một cú nhấp',
  Organization: 'Tổ chức',
  'Out Tokens': 'Token ra',
  'Pick prompt files': 'Chọn tệp prompt',
  'Preset for this key': 'Preset cho khóa này',
  'Preset prompt': 'Prompt preset',
  'Preset source': 'Nguồn preset',
  'Next accounts page': 'Trang tài khoản sau',
  'Previous accounts page': 'Trang tài khoản trước',
  'Production Key': 'Khóa production',
  Profile: 'Hồ sơ',
  'Ranking period': 'Kỳ xếp hạng',
  Redeem: 'Đổi thưởng',
  'Request ID': 'ID yêu cầu',
  'Requests / minute': 'Yêu cầu / phút',
  'Rotate master key': 'Xoay khóa chính',
  Round: 'Vòng',
  'Search query': 'Truy vấn tìm kiếm',
  'Semantic cache': 'Cache ngữ nghĩa',
  'Sign in through a throwaway browser': 'Đăng nhập qua trình duyệt tạm',
  'Sort keys': 'Sắp xếp khóa',
  'Sort presets': 'Sắp xếp preset',
  'Sort proxy pools': 'Sắp xếp nhóm proxy',
  'Sort the list': 'Sắp xếp danh sách',
  TTFT: 'TTFT',
  Tailscale: 'Tailscale',
  'Tester mode': 'Chế độ kiểm thử',
  'Time window': 'Khoảng thời gian',
  'Toggle auto-ping': 'Bật/tắt tự động ping',
  'Toggle connection active': 'Bật/tắt kết nối hoạt động',
  'Toggle details': 'Bật/tắt chi tiết',
  'Toggle theme': 'Đổi giao diện',
  'Turn off': 'Tắt',
  'Accounts per page': 'Số tài khoản mỗi trang',
  'Add Proxy Pool': 'Thêm nhóm proxy',
  Advance: 'Nâng cao',
  'Alert at (% of budget)': 'Cảnh báo tại (% ngân sách)',
  'Allow dashboard access via tunnel': 'Cho phép truy cập bảng điều khiển qua tunnel',
  'Autostart with dbusvn': 'Tự khởi động cùng dbusvn',
  'Binding mode': 'Chế độ liên kết',
  'Breakdown by Model': 'Phân tích theo mô hình',
  'Breakdown by Provider': 'Phân tích theo nhà cung cấp',
  'Budget window in minutes': 'Cửa sổ ngân sách (phút)',
  'Cached / Total Req': 'Cache / Tổng yêu cầu',
  'Chart metric': 'Chỉ số biểu đồ',
  'Client IP': 'IP máy khách',
  'Custom URL Suffix': 'Hậu tố URL tùy chỉnh',
  'Default request template': 'Mẫu yêu cầu mặc định',
  Detectors: 'Bộ phát hiện',
  'Disable Tunnel': 'Tắt Tunnel',
  'Excludes (deny)': 'Loại trừ (từ chối)',
  'Explicit context window in tokens': 'Cửa sổ ngữ cảnh tường minh (token)',
  'Filter by provider prefix': 'Lọc theo tiền tố nhà cung cấp',
  'Filter policies by scope': 'Lọc chính sách theo phạm vi',
  'Global scope only — no key': 'Chỉ phạm vi toàn cục — không có khóa',
  'Model id for this key': 'ID mô hình cho khóa này',
  'Model id to resolve': 'ID mô hình cần phân giải',
  'Body': 'Nội dung',
}
Object.assign(VI, VI_EXTRA)

let current: Lang = 'en'
let mo: MutationObserver | null = null
const textState = new WeakMap<Text, { src: string; out: string }>()
const attrState = new WeakMap<Element, Map<string, { src: string; out: string }>>()

const SKIP_SELECTOR =
  'script,style,textarea,code,pre,noscript,[contenteditable],[translate="no"],.material-symbols-outlined,.material-symbols-rounded,.material-symbols-sharp'

function skipped(el: Element | null): boolean {
  return !!el?.closest(SKIP_SELECTOR)
}

function translateText(node: Text): void {
  const raw = node.nodeValue ?? ''
  const st = textState.get(node)
  if (current === 'en') {
    if (st && raw === st.out && raw !== st.src) node.nodeValue = st.src
    if (st) textState.delete(node)
    return
  }
  const src = st && raw === st.out ? st.src : raw
  const m = src.match(/^(\s*)([\s\S]*?)(\s*)$/)
  const key = (m?.[2] ?? '').replace(/\s+/g, ' ').trim()
  const tr = key ? VI[key] : undefined
  if (tr === undefined) {
    if (st) textState.delete(node)
    return
  }
  const out = (m?.[1] ?? '') + tr + (m?.[3] ?? '')
  if (st) {
    st.src = src
    st.out = out
  } else {
    textState.set(node, { src, out })
  }
  if (raw !== out) node.nodeValue = out
}

function translateAttr(el: Element, attr: TranslatedAttr): void {
  const raw = el.getAttribute(attr)
  if (raw == null) return
  let states = attrState.get(el)
  const st = states?.get(attr)
  if (current === 'en') {
    if (st && raw === st.out && raw !== st.src) el.setAttribute(attr, st.src)
    if (st) states?.delete(attr)
    return
  }
  const src = st && raw === st.out ? st.src : raw
  const m = src.match(/^(\s*)([\s\S]*?)(\s*)$/)
  const key = (m?.[2] ?? '').replace(/\s+/g, ' ').trim()
  const tr = key ? VI[key] : undefined
  if (tr === undefined) return
  const out = (m?.[1] ?? '') + tr + (m?.[3] ?? '')
  if (!states) {
    states = new Map()
    attrState.set(el, states)
  }
  const prev = states.get(attr)
  if (prev) {
    prev.src = src
    prev.out = out
  } else {
    states.set(attr, { src, out })
  }
  if (raw !== out) el.setAttribute(attr, out)
}

function walk(root: Node): void {
  if (root.nodeType === Node.TEXT_NODE) {
    const p = root.parentElement
    if (!p || skipped(p)) return
    if (p.tagName === 'OPTION' && !p.hasAttribute('value')) return
    translateText(root as Text)
    return
  }
  if (root.nodeType === Node.ELEMENT_NODE) {
    const el = root as Element
    if (skipped(el)) return
    for (const a of TRANSLATED_ATTRS) translateAttr(el, a)
  }
  for (let c = root.firstChild; c; c = c.nextSibling) walk(c)
}

function applyAll(): void {
  if (typeof document === 'undefined' || !document.body) return
  walk(document.body)
  document.documentElement.lang = current === 'vi' ? 'vi' : 'en'
}

function observe(): void {
  if (mo || typeof MutationObserver === 'undefined') return
  mo = new MutationObserver((mutations) => {
    for (const m of mutations) {
      if (m.type === 'characterData') walk(m.target)
      else if (m.type === 'attributes') {
        if (m.target instanceof Element && !skipped(m.target)) {
          translateAttr(m.target, m.attributeName as TranslatedAttr)
        }
      } else for (const n of m.addedNodes) walk(n)
    }
  })
  mo.observe(document.body, {
    childList: true,
    subtree: true,
    characterData: true,
    attributes: true,
    attributeFilter: [...TRANSLATED_ATTRS],
  })
}

export function getLang(): Lang {
  return current
}

export function setLang(lang: Lang): void {
  current = lang
  try {
    localStorage.setItem(STORAGE_KEY, lang)
  } catch {}
  applyAll()
}

export function toggleLang(): Lang {
  setLang(current === 'vi' ? 'en' : 'vi')
  return current
}

export function initI18n(): void {
  let stored: string | null = null
  try {
    stored = localStorage.getItem(STORAGE_KEY)
  } catch {}
  const browser = typeof navigator !== 'undefined' ? navigator.language.toLowerCase() : ''
  current = stored === 'vi' || stored === 'en' ? stored : browser.startsWith('vi') ? 'vi' : 'en'
  applyAll()
  observe()
}
