import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';

interface Props {
  login: string;
  src?: string | null;
  githubId?: number;
  size?: 'sm' | 'md' | 'lg';
}

export function UserAvatar({ login, src, githubId, size = 'md' }: Props) {
  const image =
    githubId === undefined ? src : `https://avatars.githubusercontent.com/u/${githubId}?s=64`;
  return (
    <Avatar size={size === 'md' ? 'default' : size} aria-hidden="true">
      {image && <AvatarImage src={image} alt="" />}
      <AvatarFallback className="bg-sidebar-primary font-semibold text-sidebar-primary-foreground">
        {login.slice(0, 2).toUpperCase()}
      </AvatarFallback>
    </Avatar>
  );
}
