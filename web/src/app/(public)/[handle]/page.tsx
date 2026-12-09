import { ProfilePage, profileMetadata } from "@/features/profile/profile-page";

export function generateMetadata({ params }: PageProps<"/[handle]">) {
  return profileMetadata(params, "posts");
}

export default function Page({ params }: PageProps<"/[handle]">) {
  return <ProfilePage params={params} tab="posts" />;
}
