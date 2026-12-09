import { ProfilePage, profileMetadata } from "@/features/profile/profile-page";

export function generateMetadata({ params }: PageProps<"/[handle]/media">) {
  return profileMetadata(params, "media");
}

export default function Page({ params }: PageProps<"/[handle]/media">) {
  return <ProfilePage params={params} tab="media" />;
}
