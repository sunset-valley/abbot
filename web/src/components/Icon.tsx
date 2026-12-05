// Icons come from Lucide (https://lucide.dev, ISC license). They are stroke
// icons that take the text color; the names here are the app's own, so a
// call site never imports Lucide directly.
import {
  Activity,
  Archive,
  ArrowUp,
  Bell,
  Book,
  BookX,
  Bot,
  CalendarDays,
  Circle,
  CircleCheck,
  ChartLine,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Ellipsis,
  Eye,
  EyeOff,
  ExternalLink,
  File,
  Globe,
  Hash,
  Image,
  KeyRound,
  LayoutGrid,
  LogOut,
  Mail,
  MapPin,
  Navigation,
  Menu,
  MessageCircleQuestionMark,
  MessageSquare,
  Monitor,
  PanelLeft,
  PanelRight,
  Pencil,
  Plus,
  RefreshCw,
  Rss,
  Search,
  Settings,
  Square,
  Star,
  Terminal,
  Trash2,
  TriangleAlert,
  Upload,
  Wallet,
  Play,
  Pause,
  X,
  type LucideIcon,
  ListTodo,
} from "lucide-react";

const icons = {
  search: Search,
  plus: Plus,
  x: X,
  menu: Menu,
  panelLeft: PanelLeft,
  panelRight: PanelRight,
  settings: Settings,
  book: Book,
  bookOff: BookX,
  bot: Bot,
  hash: Hash,
  arrowUp: ArrowUp,
  file: File,
  monitor: Monitor,
  terminal: Terminal,
  globe: Globe,
  chevronDown: ChevronDown,
  chevronRight: ChevronRight,
  chevronLeft: ChevronLeft,
  archive: Archive,
  pencil: Pencil,
  copy: Copy,
  upload: Upload,
  download: Download,
  trash: Trash2,
  logout: LogOut,
  refresh: RefreshCw,
  bell: Bell,
  chart: ChartLine,
  pulse: Activity,
  message: MessageSquare,
  more: Ellipsis,
  stop: Square,
  check: Check,
  key: KeyRound,
  clock: Clock,
  mail: Mail,
  star: Star,
  starFilled: Star,
  external: ExternalLink,
  image: Image,
  calendar: CalendarDays,
  question: MessageCircleQuestionMark,
  wallet: Wallet,
  play: Play,
  pause: Pause,
  apps: LayoutGrid,
  rss: Rss,
  eye: Eye,
  eyeOff: EyeOff,
  mapPin: MapPin,
  navigation: Navigation,
  alert: TriangleAlert,
  checkCircle: CircleCheck,
  circle: Circle,
  listTodo: ListTodo,
} satisfies Record<string, LucideIcon>;

// Icons that read as solid shapes rather than outlines.
const filled = new Set<IconName>(["stop", "starFilled"]);

export type IconName = keyof typeof icons;

export function Icon({
  name,
  size = 16,
  className,
}: {
  name: IconName;
  size?: number;
  className?: string;
}) {
  const Svg = icons[name];
  return (
    <Svg
      className={className ? `icon ${className}` : "icon"}
      size={size}
      strokeWidth={1.75}
      fill={filled.has(name) ? "currentColor" : "none"}
      aria-hidden="true"
    />
  );
}
